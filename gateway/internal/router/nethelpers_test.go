package router_test

import (
	"net"
)

func netListen() (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

func splitHostPort(addr string) (string, string, error) {
	return net.SplitHostPort(addr)
}
