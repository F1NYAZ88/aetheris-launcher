package serverping

import (
	"bytes"
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestParseServerAddress(t *testing.T) {
	host, port := ParseServerAddress(DefaultServerIP)
	if host != DefaultServerIP || port != 25565 {
		t.Fatalf("unexpected parse result: %q:%d", host, port)
	}

	host2, port2 := ParseServerAddress("159.194.243.222:25577")
	if host2 != "159.194.243.222" || port2 != 25577 {
		t.Fatalf("unexpected host:port parse: %q:%d", host2, port2)
	}

	host3, port3 := ParseServerAddress("  ")
	if host3 != "" || port3 != 25565 {
		t.Fatalf("unexpected empty parse: %q:%d", host3, port3)
	}

	if h, p := ParseServerAddress("[::1]:25577"); h != "::1" || p != 25577 {
		t.Fatalf("unexpected ipv6 host:port parse: %q:%d", h, p)
	}
	if h, p := ParseServerAddress("[::1]"); h != "::1" || p != 25565 {
		t.Fatalf("unexpected bracketed ipv6 parse: %q:%d", h, p)
	}
	if h, p := ParseServerAddress("2001:db8::1"); h != "2001:db8::1" || p != 25565 {
		t.Fatalf("unexpected bare ipv6 parse: %q:%d", h, p)
	}
}

func TestPingMinecraftServerLoopback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 512)
		_, _ = conn.Read(buf)

		payload, _ := json.Marshal(map[string]any{
			"version": map[string]any{"name": "26.3"},
			"players": map[string]any{"online": 5, "max": 20, "sample": []map[string]string{{"name": "§bAlex_1\n"}, {"name": "<> "}, {"name": "1234567890123456789"}}},
		})
		var body bytes.Buffer
		body.Write(encodeVarInt(len(payload)))
		body.Write(payload)
		pkt := buildPacket(0x00, body.Bytes())
		_, _ = conn.Write(pkt)
	}()

	res := PingMinecraftServer(ln.Addr().String(), 2*time.Second)
	if !res.OK || !res.Online {
		t.Fatalf("expected online ping, got %+v", res)
	}
	if len(res.PlayersSample) != 2 || res.PlayersSample[0] != "Alex_1" || res.PlayersSample[1] != "1234567890123456" {
		t.Fatal(res.PlayersSample)
	}
	if res.PlayersOnline != 5 || res.PlayersMax != 20 || res.VersionName != "26.3" {
		t.Fatalf("unexpected ping payload: %+v", res)
	}
}
