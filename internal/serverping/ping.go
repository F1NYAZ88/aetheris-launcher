package serverping

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// DefaultServerIP is the built-in community Minecraft 26.3 server address.
const DefaultServerIP = "159.194.243.222"

// StatusResult describes a Minecraft Server List Ping outcome.
type StatusResult struct {
	OK            bool     `json:"ok"`
	Online        bool     `json:"online"`
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	PlayersSample []string `json:"playersSample,omitempty"`
	PlayersOnline int      `json:"playersOnline"`
	PlayersMax    int      `json:"playersMax"`
	VersionName   string   `json:"versionName,omitempty"`
	PingMs        int64    `json:"pingMs,omitempty"`
	Error         string   `json:"error,omitempty"`
}

// ParseServerAddress splits host[:port] (including bracketed IPv6), defaulting port to 25565.
func ParseServerAddress(address string) (string, int) {
	raw := strings.TrimSpace(address)
	if raw == "" {
		return "", 25565
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		return raw[1 : len(raw)-1], 25565
	}
	if host, portStr, err := net.SplitHostPort(raw); err == nil {
		if portNum, err := strconv.Atoi(strings.TrimSpace(portStr)); err == nil && portNum > 0 && portNum <= 65535 {
			return strings.TrimSpace(host), portNum
		}
	}
	if net.ParseIP(raw) != nil {
		return raw, 25565
	}
	if idx := strings.LastIndex(raw, ":"); idx > 0 && !strings.Contains(raw, "]") {
		hostPart := strings.TrimSpace(raw[:idx])
		portNum, err := strconv.Atoi(strings.TrimSpace(raw[idx+1:]))
		if err == nil && portNum > 0 && portNum <= 65535 {
			return hostPart, portNum
		}
	}
	return raw, 25565
}

func encodeVarInt(v int) []byte {
	var buf []byte
	u := uint32(v)
	for {
		if (u &^ 0x7f) == 0 {
			return append(buf, byte(u))
		}
		buf = append(buf, byte((u&0x7f)|0x80))
		u >>= 7
	}
}

func readVarInt(r io.Reader) (int, error) {
	var numRead int
	var result int
	var b [1]byte
	for {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, err
		}
		result |= int(b[0]&0x7f) << (7 * numRead)
		numRead++
		if numRead > 5 {
			return 0, errors.New("VarInt too big")
		}
		if (b[0] & 0x80) == 0 {
			return result, nil
		}
	}
}

func buildPacket(packetID int, payload []byte) []byte {
	idBytes := encodeVarInt(packetID)
	bodyLen := len(idBytes) + len(payload)
	var out bytes.Buffer
	out.Write(encodeVarInt(bodyLen))
	out.Write(idBytes)
	out.Write(payload)
	return out.Bytes()
}

// PingMinecraftServer performs a modern Minecraft Server List Ping over TCP.
func PingMinecraftServer(address string, timeout time.Duration) StatusResult {
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	host, port := ParseServerAddress(address)
	if host == "" {
		return StatusResult{OK: false, Online: false, Port: 25565, Error: "Адрес сервера не указан"}
	}

	target := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", target, timeout)
	if err != nil {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: err.Error()}
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// Build handshake packet (protocol=-1, host, port, nextState=1)
	var hsPayload bytes.Buffer
	hsPayload.Write(encodeVarInt(-1))
	hsPayload.Write(encodeVarInt(len(host)))
	hsPayload.WriteString(host)
	_ = binary.Write(&hsPayload, binary.BigEndian, uint16(port))
	hsPayload.Write(encodeVarInt(1))

	handshake := buildPacket(0x00, hsPayload.Bytes())
	statusReq := buildPacket(0x00, nil)

	started := time.Now()
	if _, err := conn.Write(append(handshake, statusReq...)); err != nil {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: err.Error()}
	}

	packetLen, err := readVarInt(conn)
	if err != nil {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: err.Error()}
	}
	if packetLen <= 0 || packetLen > 1024*1024 {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: fmt.Sprintf("invalid packet length %d", packetLen)}
	}

	packetBuf := make([]byte, packetLen)
	if _, err := io.ReadFull(conn, packetBuf); err != nil {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: err.Error()}
	}

	reader := bytes.NewReader(packetBuf)
	packetID, err := readVarInt(reader)
	if err != nil {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: err.Error()}
	}
	if packetID != 0x00 {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: fmt.Sprintf("unexpected packet %d", packetID)}
	}

	strLen, err := readVarInt(reader)
	if err != nil {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: err.Error()}
	}
	if strLen < 0 || strLen > reader.Len() {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: "truncated status payload"}
	}

	jsonBytes := make([]byte, strLen)
	if _, err := io.ReadFull(reader, jsonBytes); err != nil {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: err.Error()}
	}

	var parsed struct {
		Version struct {
			Name string `json:"name"`
		} `json:"version"`
		Players struct {
			Sample []struct {
				Name string `json:"name"`
			} `json:"sample"`
			Online int `json:"online"`
			Max    int `json:"max"`
		} `json:"players"`
	}
	if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
		return StatusResult{OK: false, Online: false, Host: host, Port: port, Error: err.Error()}
	}

	var names []string
	for _, p := range parsed.Players.Sample {
		var name []rune
		format := false
		for _, c := range p.Name {
			if format {
				format = false
				continue
			}
			if c == '§' {
				format = true
				continue
			}
			if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' {
				name = append(name, c)
			}
			if len(name) == 16 {
				break
			}
		}
		if len(name) > 0 {
			names = append(names, string(name))
		}
		if len(names) == 50 {
			break
		}
	}
	pingMs := measurePingPong(conn, started)
	if pingMs < 1 {
		pingMs = 1
	}

	return StatusResult{
		OK:            true,
		Online:        true,
		Host:          host,
		Port:          port,
		PlayersSample: names,
		PlayersOnline: parsed.Players.Online,
		PlayersMax:    parsed.Players.Max,
		VersionName:   parsed.Version.Name,
		PingMs:        pingMs,
	}
}

func measurePingPong(conn net.Conn, fallbackStart time.Time) int64 {
	fallback := time.Since(fallbackStart).Milliseconds()
	var payload [8]byte
	nonce := time.Now().UnixNano()
	binary.BigEndian.PutUint64(payload[:], uint64(nonce))
	pingPkt := buildPacket(0x01, payload[:])
	pingStart := time.Now()
	if _, err := conn.Write(pingPkt); err != nil {
		return fallback
	}
	pktLen, err := readVarInt(conn)
	if err != nil || pktLen <= 0 || pktLen > 64 {
		return fallback
	}
	buf := make([]byte, pktLen)
	if _, err := io.ReadFull(conn, buf); err != nil {
		return fallback
	}
	r := bytes.NewReader(buf)
	pktID, err := readVarInt(r)
	if err != nil || pktID != 0x01 || r.Len() != 8 {
		return fallback
	}
	return time.Since(pingStart).Milliseconds()
}
