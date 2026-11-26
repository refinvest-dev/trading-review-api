package httpserver

import (
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

type queuedListener struct {
	connections chan net.Conn
	closed      chan struct{}
	once        sync.Once
}

func (l *queuedListener) Accept() (net.Conn, error) {
	select {
	case connection := <-l.connections:
		return connection, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *queuedListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *queuedListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestConnectionLimitRejectsExcessAndReleasesExactlyOnce(t *testing.T) {
	source := &queuedListener{connections: make(chan net.Conn, 1), closed: make(chan struct{})}
	defer source.Close()
	listener := &limitedListener{Listener: source, slots: make(chan struct{}, 1)}
	first, peer := net.Pipe()
	defer peer.Close()
	source.connections <- first
	accepted, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()

	rejected, rejectedPeer := net.Pipe()
	defer rejectedPeer.Close()
	source.connections <- rejected
	next := make(chan net.Conn, 1)
	go func() {
		connection, _ := listener.Accept()
		next <- connection
	}()
	_ = rejectedPeer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := rejectedPeer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("excess connection was not closed")
	}
	_ = accepted.Close()
	_ = accepted.Close()
	if len(listener.slots) != 0 {
		t.Fatal("closed connection retained capacity")
	}

	third, thirdPeer := net.Pipe()
	defer thirdPeer.Close()
	source.connections <- third
	select {
	case connection := <-next:
		if connection == nil {
			t.Fatal("released capacity was not reusable")
		}
		_ = connection.Close()
	case <-time.After(time.Second):
		t.Fatal("accept did not resume after capacity release")
	}
}
