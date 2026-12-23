package launcher

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"aetheris-launcher/internal/serverping"
)

// Only interpret paths we own. Copy other NBT payloads verbatim, including
// Java modified UTF-8 strings, resource-pack flags, icons and mod metadata.
type nbtReader struct {
	data []byte
	pos  int
	err  error
}

var invalidNBT = errors.New("повреждён или не поддерживается servers.dat")

func (r *nbtReader) take(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.data)-r.pos {
		r.err = invalidNBT
		return nil
	}
	r.pos += n
	return r.data[r.pos-n : r.pos]
}

func (r *nbtReader) number(n int) int {
	v := 0
	for _, b := range r.take(n) {
		v = v<<8 | int(b)
	}
	return v
}

func (r *nbtReader) str() string { return string(r.take(r.number(2))) }

func (r *nbtReader) compound(depth int, visit func(int, string) bool) {
	for r.err == nil {
		t := r.number(1)
		if t == 0 {
			return
		}
		name := r.str()
		if visit == nil || !visit(t, name) {
			r.skip(t, depth+1)
		}
	}
}

func (r *nbtReader) skip(t, depth int) {
	if depth > 64 {
		r.err = invalidNBT
		return
	}
	switch t {
	case 1, 2, 3, 4, 5, 6:
		r.take([]int{0, 1, 2, 4, 8, 4, 8}[t])
	case 7, 11, 12:
		size := 1
		if t == 11 {
			size = 4
		} else if t == 12 {
			size = 8
		}
		n := r.number(4)
		if n > (len(r.data)-r.pos)/size {
			r.err = invalidNBT
			return
		}
		r.take(n * size)
	case 8:
		r.take(r.number(2))
	case 9:
		typ, n := r.number(1), r.number(4)
		if typ > 12 || n > len(r.data)-r.pos {
			r.err = invalidNBT
			return
		}
		for i := 0; i < n && r.err == nil; i++ {
			r.skip(typ, depth+1)
		}
	case 10:
		r.compound(depth, nil)
	default:
		r.err = invalidNBT
	}
}

func nbtString(s string) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...)
}

func serverList(data []byte) ([]byte, error) {
	if len(data) == 0 {
		data = []byte{10, 0, 0, 0}
	}
	r := nbtReader{data: data}
	if r.number(1) != 10 {
		return nil, invalidNBT
	}
	r.str()
	var list bytes.Buffer
	start, end, count := -1, 0, 0
	found := false
	r.compound(0, func(t int, key string) bool {
		if key != "servers" {
			return false
		}
		if t != 9 || start >= 0 {
			r.err = invalidNBT
			return true
		}
		start = r.pos
		typ, n := r.number(1), r.number(4)
		if (typ != 10 && !(typ == 0 && n == 0)) || n > len(data)-r.pos {
			r.err = invalidNBT
			return true
		}
		for i := 0; i < n && r.err == nil; i++ {
			begin := r.pos
			var ip string
			nameStart, nameEnd, hidden := -1, 0, -1
			r.compound(2, func(tag int, name string) bool {
				if tag == 1 && name == "hidden" {
					hidden = r.pos
					r.take(1)
					return true
				}
				if tag != 8 {
					return false
				}
				switch name {
				case "ip":
					ip = r.str()
				case "name":
					nameStart = r.pos
					r.str()
					nameEnd = r.pos
				default:
					return false
				}
				return true
			})
			if r.err != nil {
				return true
			}
			host, port := serverping.ParseServerAddress(ip)
			if strings.TrimSuffix(strings.ToLower(host), ".") == serverping.DefaultServerIP && port == 25565 {
				if found {
					continue
				}
				found = true
				// Quick Play saves recent destinations as hidden entries in 26.3.
				// Promote only our address, keeping the other per-server settings.
				record := data[begin:r.pos]
				if hidden >= 0 && data[hidden] != 0 {
					record = bytes.Clone(record)
					record[hidden-begin] = 0
				}
				if nameStart < 0 {
					list.WriteString("\x08\x00\x04name")
					nameStart = begin
					nameEnd = begin
				}
				list.Write(record[:nameStart-begin])
				list.Write(nbtString("Aetheris"))
				list.Write(record[nameEnd-begin:])
			} else {
				list.Write(data[begin:r.pos])
			}
			count++
		}
		end = r.pos
		return true
	})
	if r.err != nil || r.pos != len(data) {
		return nil, invalidNBT
	}
	if !found {
		list.WriteString("\x08\x00\x04name")
		list.Write(nbtString("Aetheris"))
		list.WriteString("\x08\x00\x02ip")
		list.Write(nbtString(serverping.DefaultServerIP))
		list.WriteString("\x01\x00\x0bhideAddress\x00\x00")
		count++
	}
	var out bytes.Buffer
	if start < 0 {
		end = len(data) - 1
		out.Write(data[:end])
		out.WriteString("\x09\x00\x07servers")
	} else {
		out.Write(data[:start])
	}
	out.WriteByte(10)
	out.Write(binary.BigEndian.AppendUint32(nil, uint32(count)))
	out.Write(list.Bytes())
	out.Write(data[end:])
	return out.Bytes(), nil
}

func ensureCommunityServer(dir string) error {
	path := filepath.Join(dir, "servers.dat")
	var raw []byte
	f, err := os.Open(path)
	if err == nil {
		const limit = 32 << 20
		raw, err = io.ReadAll(io.LimitReader(f, limit+1))
		f.Close()
		if err != nil {
			return err
		}
		if len(raw) > limit {
			return fmt.Errorf("servers.dat больше %d МБ", limit>>20)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	updated, err := serverList(raw)
	if err != nil || bytes.Equal(updated, raw) {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".servers-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(updated); err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
