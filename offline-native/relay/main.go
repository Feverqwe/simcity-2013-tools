package main

import (
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"sync"
	"time"
)

const (
	traceMagic   = "SC13RLY1"
	traceLimit   = 64 << 20
	relayAddress = "127.0.0.1:43219"
	toLauncher   = 1
	fromLauncher = 2
)

func main() {
	path := flag.String("out", "", "new local file for the capture")
	duration := flag.Duration("duration", 2*time.Minute, "maximum capture time")
	flag.Parse()
	if *path == "" || *duration <= 0 || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *duration)
	defer cancel()
	if err := capture(ctx, *path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func capture(ctx context.Context, path string) error {
	listener, err := net.Listen("tcp4", relayAddress)
	if err != nil {
		return err
	}
	defer listener.Close()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	trace, err := newTrace(file)
	if err != nil {
		return err
	}
	fmt.Println("READY", relayAddress)
	if err := serve(ctx, listener, "127.0.0.1:3216", trace); err != nil {
		return err
	}
	if err := trace.err; err != nil {
		return err
	}
	return file.Sync()
}

type socketTrace struct {
	out     io.Writer
	start   time.Time
	mu      sync.Mutex
	written int
	err     error
}

func newTrace(out io.Writer) (*socketTrace, error) {
	if _, err := io.WriteString(out, traceMagic); err != nil {
		return nil, err
	}
	return &socketTrace{out: out, start: time.Now(), written: len(traceMagic)}, nil
}

func (trace *socketTrace) record(id, direction uint32, content []byte) {
	trace.mu.Lock()
	defer trace.mu.Unlock()
	if trace.err != nil {
		return
	}
	var header [20]byte
	if len(content) > traceLimit-trace.written-len(header) {
		trace.err = errors.New("capture reached its local size limit; trace is incomplete")
		return
	}
	binary.LittleEndian.PutUint64(header[:8], uint64(time.Since(trace.start).Nanoseconds()))
	binary.LittleEndian.PutUint32(header[8:12], id)
	binary.LittleEndian.PutUint32(header[12:16], direction)
	binary.LittleEndian.PutUint32(header[16:], uint32(len(content)))
	for _, block := range [][]byte{header[:], content} {
		n, err := trace.out.Write(block)
		trace.written += n
		if err != nil {
			trace.err = err
			return
		}
		if n != len(block) {
			trace.err = io.ErrShortWrite
			return
		}
	}
}

func serve(ctx context.Context, listener net.Listener, upstream string, trace *socketTrace) error {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()

	var workers sync.WaitGroup
	defer func() {
		cancel()
		workers.Wait()
	}()
	var nextID uint32
	for {
		client, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		nextID++
		id := nextID
		workers.Go(func() {
			if err := forward(ctx, client.(*net.TCPConn), upstream, id, trace); err != nil && ctx.Err() == nil {
				fmt.Fprintln(os.Stderr, "relay connection:", err)
			}
		})
	}
}

func forward(ctx context.Context, client *net.TCPConn, upstream string, id uint32, trace *socketTrace) error {
	defer client.Close()
	dialer := net.Dialer{Timeout: 5 * time.Second}
	peer, err := dialer.DialContext(ctx, "tcp4", upstream)
	if err != nil {
		return err
	}
	server := peer.(*net.TCPConn)
	defer server.Close()
	stop := context.AfterFunc(ctx, func() {
		client.Close()
		server.Close()
	})
	defer stop()

	copyStream := func(target, source *net.TCPConn, direction uint32) error {
		out := transferWriter{target: target, trace: trace, id: id, direction: direction}
		_, err := io.Copy(out, source)
		if err != nil {
			client.Close()
			server.Close()
			return err
		}
		return target.CloseWrite()
	}

	sent := make(chan error, 1)
	go func() { sent <- copyStream(server, client, toLauncher) }()
	received := copyStream(client, server, fromLauncher)
	return errors.Join(<-sent, received)
}

type transferWriter struct {
	target    io.Writer
	trace     *socketTrace
	id        uint32
	direction uint32
}

func (writer transferWriter) Write(content []byte) (int, error) {
	n, err := writer.target.Write(content)
	if n > 0 {
		writer.trace.record(writer.id, writer.direction, content[:n])
	}
	return n, err
}
