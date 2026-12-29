package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"osc-mcp/mcp"
)

func main() {
	// Redirect default log output to os.Stderr to protect os.Stdout for MCP communication.
	log.SetOutput(os.Stderr)
	log.SetPrefix("[osc-mcp-main] ")

	server := mcp.NewServer()

	// Signal handling for clean shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-sigChan
		log.Println("Received termination signal, shutting down gracefully...")
		server.CloseAll()
		os.Exit(0)
	}()

	reader := bufio.NewReader(os.Stdin)
	const maxCapacity = 1024 * 1024 // 1MB limit

	log.Println("OSC-MCP Server is running. Listening on stdin...")

	for {
		line, err := readRequestLine(reader, maxCapacity)
		if err != nil {
			if err == io.EOF {
				log.Println("Stdin reached EOF. Exiting...")
				break
			}
			log.Printf("Error reading stdin line: %v\n", err)
			// Send a parse error if it exceeded limit but don't crash
			if errors.Is(err, errLineTooLong) {
				sendErrorResponse(os.Stdout, nil, -32700, "Parse error: Line limit exceeded (1MB)")
				continue
			}
			break
		}

		// Skip empty lines
		if len(line) <= 1 {
			continue
		}

		var req mcp.Request
		if err := json.Unmarshal(line, &req); err != nil {
			log.Printf("Failed to unmarshal JSON-RPC request line: %v\n", err)
			sendErrorResponse(os.Stdout, nil, -32700, "Parse error")
			continue
		}

		server.HandleRequest(os.Stdout, req)
	}

	server.CloseAll()
	log.Println("OSC-MCP Server stopped.")
}

var errLineTooLong = errors.New("line exceeds maximum length limit")

func readRequestLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if err != nil {
			if err == bufio.ErrBufferFull {
				// Chunk is full but no newline yet. Accumulate and check limit.
				line = append(line, chunk...)
				if len(line) > limit {
					discardRestOfLine(r)
					return nil, errLineTooLong
				}
				continue
			}
			// EOF or other errors
			if len(chunk) > 0 {
				line = append(line, chunk...)
			}
			return line, err
		}
		line = append(line, chunk...)
		if len(line) > limit {
			return nil, errLineTooLong
		}
		return line, nil
	}
}

func discardRestOfLine(r *bufio.Reader) {
	for {
		_, err := r.ReadSlice('\n')
		if err != nil {
			if err == bufio.ErrBufferFull {
				continue
			}
			break
		}
		break
	}
}

func sendErrorResponse(w io.Writer, id *json.RawMessage, code int, message string) {
	res := mcp.Response{
		JSONRPC: "2.0",
		Error: &mcp.RPCError{
			Code:    code,
			Message: message,
		},
		ID: id,
	}
	if bytes, err := json.Marshal(res); err == nil {
		fmt.Fprintln(w, string(bytes))
	}
}
