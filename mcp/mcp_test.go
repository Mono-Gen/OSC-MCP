package mcp

import (
	"sync"
	"testing"
)

func TestServerStartStopListenRace(t *testing.T) {
	s := NewServer()
	defer s.CloseAll()

	var wg sync.WaitGroup
	// Concurrently Start and Stop listening on different ports to test thread-safety
	for i := 0; i < 20; i++ {
		port := 12000 + i
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			_ = s.StartListen("127.0.0.1", p)
			_ = s.StopListen(p)
		}(port)
	}
	wg.Wait()
}
