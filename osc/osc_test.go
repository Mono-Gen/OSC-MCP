package osc

import (
	"bytes"
	"encoding/binary"
	"math"
	"net"
	"strings"
	"testing"
	"time"
)

func TestEncodeDecodeMessage(t *testing.T) {
	tests := []struct {
		name    string
		message Message
	}{
		{
			name: "Simple message with int and float",
			message: Message{
				Address: "/test/address",
				Args: []Argument{
					{Type: "int", Value: int32(42)},
					{Type: "float", Value: float32(3.14)},
				},
			},
		},
		{
			name: "Message with string and bool",
			message: Message{
				Address: "/another/test",
				Args: []Argument{
					{Type: "string", Value: "hello"},
					{Type: "bool", Value: true},
					{Type: "bool", Value: false},
				},
			},
		},
		{
			name: "Address and type tag padding alignment tests",
			message: Message{
				Address: "/abc", // 4 chars -> aligned with 4 null bytes
				Args: []Argument{
					{Type: "string", Value: "abcd"}, // 4 chars -> aligned with 4 null bytes
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, err := EncodeMessage(tt.message)
			if err != nil {
				t.Fatalf("failed to encode: %v", err)
			}

			// Ensure packet is 4-byte aligned
			if len(encoded)%4 != 0 {
				t.Errorf("encoded packet length %d is not a multiple of 4", len(encoded))
			}

			decodedList, err := DecodePacket(encoded)
			if err != nil {
				t.Fatalf("failed to decode: %v", err)
			}

			if len(decodedList) != 1 {
				t.Fatalf("expected 1 message, got %d", len(decodedList))
			}

			decoded := decodedList[0]
			if decoded.Address != tt.message.Address {
				t.Errorf("expected address %s, got %s", tt.message.Address, decoded.Address)
			}

			if len(decoded.Args) != len(tt.message.Args) {
				t.Fatalf("expected %d args, got %d", len(tt.message.Args), len(decoded.Args))
			}

			for i, arg := range decoded.Args {
				expectedArg := tt.message.Args[i]
				if arg.Type != expectedArg.Type {
					t.Errorf("arg %d: expected type %s, got %s", i, expectedArg.Type, arg.Type)
				}

				switch arg.Type {
				case "int":
					var exp int32
					switch v := expectedArg.Value.(type) {
					case int32:
						exp = v
					case int:
						exp = int32(v)
					}
					got := arg.Value.(int32)
					if got != exp {
						t.Errorf("arg %d: expected value %v, got %v", i, exp, got)
					}
				case "float":
					var exp float32
					switch v := expectedArg.Value.(type) {
					case float32:
						exp = v
					case float64:
						exp = float32(v)
					}
					got := arg.Value.(float32)
					if math.Abs(float64(got-exp)) > 1e-6 {
						t.Errorf("arg %d: expected value %v, got %v", i, exp, got)
					}
				case "string":
					got := arg.Value.(string)
					exp := expectedArg.Value.(string)
					if got != exp {
						t.Errorf("arg %d: expected value %s, got %s", i, exp, got)
					}
				case "bool":
					got := arg.Value.(bool)
					exp := expectedArg.Value.(bool)
					if got != exp {
						t.Errorf("arg %d: expected value %v, got %v", i, exp, got)
					}
				}
			}
		})
	}
}

func TestDecodeBundle(t *testing.T) {
	var buf bytes.Buffer
	buf.Write([]byte("#bundle\x00"))
	buf.Write([]byte{0, 0, 0, 0, 0, 0, 0, 1})

	// Msg 1
	msg1, _ := EncodeMessage(Message{Address: "/m1"})
	size1 := make([]byte, 4)
	binary.BigEndian.PutUint32(size1, uint32(len(msg1)))
	buf.Write(size1)
	buf.Write(msg1)

	// Msg 2
	msg2, _ := EncodeMessage(Message{
		Address: "/m2",
		Args:    []Argument{{Type: "int", Value: 42}},
	})
	size2 := make([]byte, 4)
	binary.BigEndian.PutUint32(size2, uint32(len(msg2)))
	buf.Write(size2)
	buf.Write(msg2)

	decoded, err := DecodePacket(buf.Bytes())
	if err != nil {
		t.Fatalf("failed to decode bundle: %v", err)
	}

	if len(decoded) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(decoded))
	}

	if decoded[0].Address != "/m1" {
		t.Errorf("expected /m1, got %s", decoded[0].Address)
	}
	if decoded[1].Address != "/m2" {
		t.Errorf("expected /m2, got %s", decoded[1].Address)
	}
	if decoded[1].Args[0].Value.(int32) != 42 {
		t.Errorf("expected 42, got %v", decoded[1].Args[0].Value)
	}
}

func TestInvalidPackets(t *testing.T) {
	// Test empty
	_, err := DecodePacket([]byte{})
	if err == nil {
		t.Error("expected error for empty packet")
	}

	// Test invalid address
	_, err = DecodePacket([]byte("invalid_no_slash\x00\x00\x00\x00,\x00\x00\x00"))
	if err == nil {
		t.Error("expected error for invalid address")
	}

	// Test invalid int size
	msgBytes, _ := EncodeMessage(Message{
		Address: "/test",
		Args:    []Argument{{Type: "int", Value: 10}},
	})
	// Truncate the last 2 bytes of the int32 argument
	truncated := msgBytes[:len(msgBytes)-2]
	_, err = DecodePacket(truncated)
	if err == nil {
		t.Error("expected error for truncated packet")
	}

	// Test nested bundle depth limit
	// Create a deeply nested bundle (depth 17, exceeding the limit of 16)
	var nested []byte
	// Base message
	nested, _ = EncodeMessage(Message{Address: "/leaf"})
	for i := 0; i < 17; i++ {
		var buf bytes.Buffer
		buf.Write([]byte("#bundle\x00"))
		buf.Write([]byte{0, 0, 0, 0, 0, 0, 0, 1}) // Timetag

		size := make([]byte, 4)
		binary.BigEndian.PutUint32(size, uint32(len(nested)))
		buf.Write(size)
		buf.Write(nested)
		nested = buf.Bytes()
	}

	_, err = DecodePacket(nested)
	if err == nil {
		t.Error("expected error for exceeding nested bundle limit")
	}
}

func TestEncodeInvalidBool(t *testing.T) {
	// Encoding with non-bool value for bool type should fail
	_, err := EncodeMessage(Message{
		Address: "/test",
		Args:    []Argument{{Type: "bool", Value: "not_a_bool"}},
	})
	if err == nil {
		t.Error("expected error when encoding non-bool value for bool type")
	}
}

func TestIsAllowedIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		// 同じPC
		{"127.0.0.1", true}, {"::1", true},
		// プライベート(範囲の両端と、そのすぐ外側)
		{"10.0.0.0", true}, {"10.255.255.255", true}, {"9.255.255.255", false}, {"11.0.0.0", false},
		{"172.16.0.0", true}, {"172.31.255.255", true}, {"172.15.255.255", false}, {"172.32.0.0", false},
		{"192.168.0.0", true}, {"192.168.255.255", true}, {"192.167.255.255", false}, {"192.169.0.0", false},
		{"fd00::1", true}, {"::ffff:192.168.1.10", true},
		// リンクローカルと、ルーターを越えないブロードキャスト
		{"169.254.1.1", true}, {"fe80::1", true}, {"255.255.255.255", true},
		// インターネット側・マルチキャスト・未指定
		{"8.8.8.8", false}, {"203.0.113.1", false}, {"::ffff:8.8.8.8", false},
		{"2001:db8::1", false}, {"239.0.0.1", false}, {"0.0.0.0", false},
	}
	for _, v := range []string{"", "false", "1"} {
		t.Setenv("OSC_ALLOW_EXTERNAL", v)
		for _, c := range cases {
			ip := net.ParseIP(c.ip)
			if ip == nil {
				t.Fatalf("invalid test address %s", c.ip)
			}
			if got := isAllowedIP(ip); got != c.want {
				t.Errorf("OSC_ALLOW_EXTERNAL=%q: isAllowedIP(%s) = %v, want %v", v, c.ip, got, c.want)
			}
		}
	}
	// "true" のときだけ制限を外す。実際には外部へ送らず、判定だけを確かめる
	t.Setenv("OSC_ALLOW_EXTERNAL", "true")
	if !isAllowedIP(net.ParseIP("203.0.113.1")) {
		t.Error("external address should be allowed with OSC_ALLOW_EXTERNAL=true")
	}
}

func TestSendOSCBlocksExternal(t *testing.T) {
	t.Setenv("OSC_ALLOW_EXTERNAL", "")
	// 203.0.113.0/24 は文書用のアドレスで、実在の機器には届かない
	err := SendOSC("203.0.113.1", 9000, Message{Address: "/test"})
	if err == nil || !strings.Contains(err.Error(), "OSC_ALLOW_EXTERNAL") {
		t.Errorf("expected a blocked error that names the setting, got %v", err)
	}
}

// LAN のアドレス(このPC自身のプライベートIP)へ、既定の設定のまま届くこと
func TestSendOSCToLANAddress(t *testing.T) {
	t.Setenv("OSC_ALLOW_EXTERNAL", "")
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip(err)
	}
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
			continue
		}
		conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: n.IP})
		if err != nil {
			continue
		}
		defer conn.Close()
		if err := SendOSC(n.IP.String(), conn.LocalAddr().(*net.UDPAddr).Port, Message{Address: "/lan"}); err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		buf := make([]byte, 1024)
		size, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			t.Fatal(err)
		}
		if msgs, err := DecodePacket(buf[:size]); err != nil || len(msgs) != 1 || msgs[0].Address != "/lan" {
			t.Fatalf("unexpected message %v (%v)", msgs, err)
		}
		return
	}
	t.Skip("no private IPv4 address on this machine")
}

// 同時に送っても、互いの送信を失敗させないこと
func TestSendOSCConcurrent(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadBuffer(1 << 20)
	port := conn.LocalAddr().(*net.UDPAddr).Port

	const total = 50
	errs := make(chan error, total)
	for i := 0; i < total; i++ {
		go func() { errs <- SendOSC("localhost", port, Message{Address: "/c"}) }()
	}
	for i := 0; i < total; i++ {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 1024)
	for i := 0; i < total; i++ {
		if _, _, err := conn.ReadFromUDP(buf); err != nil {
			t.Fatalf("received %d of %d messages: %v", i, total, err)
		}
	}
}

// 受け手がいないポートへ続けて送っても、失敗にならないこと(OSCは相手の有無を確認しない)
func TestSendOSCWithoutReceiver(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	conn.Close()
	for i := 0; i < 5; i++ {
		if err := SendOSC("127.0.0.1", port, Message{Address: "/n"}); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
}
