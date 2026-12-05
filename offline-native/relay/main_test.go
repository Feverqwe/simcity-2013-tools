package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestRelayRecordsTrafficWithoutChangingIt(t *testing.T) {
	newListener := func() *net.TCPListener {
		t.Helper()
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { listener.Close() })
		return listener
	}
	upstream := newListener()
	relay := newListener()
	var raw bytes.Buffer
	trace, err := newTrace(&raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, relay, upstream.Addr().String(), trace) }()

	game, err := net.DialTCP("tcp4", nil, relay.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	deadline := time.Now().Add(4 * time.Second)
	upstream.SetDeadline(deadline)
	game.SetDeadline(deadline)
	launcher, err := upstream.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer launcher.Close()
	launcher.SetDeadline(deadline)

	exchange := func(source, destination *net.TCPConn, payload []byte) {
		t.Helper()
		if _, err := source.Write(payload); err != nil {
			t.Fatal(err)
		}
		if err := source.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(destination)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("relayed bytes differ: %x, %v", got, err)
		}
	}
	request := []byte{0, 1, 2, 255}
	reply := []byte{0, 3, 4, 254}
	exchange(game, launcher, request)
	exchange(launcher, game, reply)
	cancel()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if trace.err != nil {
		t.Fatal(trace.err)
	}

	log := raw.Bytes()
	if !bytes.HasPrefix(log, []byte(traceMagic)) {
		t.Fatal("missing capture header")
	}
	log = log[len(traceMagic):]
	streams := map[uint32][]byte{}
	for len(log) > 0 {
		if len(log) < 20 {
			t.Fatal("missing record header")
		}
		id := binary.LittleEndian.Uint32(log[8:12])
		direction := binary.LittleEndian.Uint32(log[12:16])
		length := int(binary.LittleEndian.Uint32(log[16:20]))
		log = log[20:]
		if id != 1 || length < 1 || length > len(log) {
			t.Fatal("invalid capture record")
		}
		streams[direction] = append(streams[direction], log[:length]...)
		log = log[length:]
	}
	if len(streams) != 2 || !bytes.Equal(streams[toLauncher], request) || !bytes.Equal(streams[fromLauncher], reply) {
		t.Fatalf("captured streams differ: %v", streams)
	}
}
