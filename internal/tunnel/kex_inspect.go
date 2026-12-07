package tunnel

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

const kexCaptureLimit = 8192

const msgKexInit = 20

type kexCaptureConn struct {
	net.Conn

	mu      sync.Mutex
	buf     []byte
	dropped bool
}

func newKexCaptureConn(conn net.Conn) *kexCaptureConn {
	return &kexCaptureConn{Conn: conn}
}

func (c *kexCaptureConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.mu.Lock()
		if !c.dropped {
			if room := kexCaptureLimit - len(c.buf); room > 0 {
				if n < room {
					room = n
				}
				c.buf = append(c.buf, p[:room]...)
			}
			if len(c.buf) >= kexCaptureLimit {
				c.dropped = true
			}
		}
		c.mu.Unlock()
	}
	return n, err
}

func (c *kexCaptureConn) captured() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.buf...)
}

func (c *kexCaptureConn) stop() {
	c.mu.Lock()
	c.buf = nil
	c.dropped = true
	c.mu.Unlock()
}

func serverKexAlgorithms(raw []byte) []string {
	data := raw

	if bytes.HasPrefix(data, []byte("SSH-")) {
		if idx := bytes.Index(data, []byte("\n")); idx >= 0 {
			data = data[idx+1:]
		}
	}
	for len(data) >= 6 {
		packetLength := int(binary.BigEndian.Uint32(data[:4]))

		if packetLength < 6 || packetLength > 256*1024 || len(data) < 4+packetLength {
			return nil
		}
		paddingLength := int(data[4])
		payloadLength := packetLength - paddingLength - 1
		if payloadLength <= 0 {
			return nil
		}
		payload := data[5 : 5+payloadLength]
		if payload[0] != msgKexInit {

			data = data[4+packetLength:]
			continue
		}

		if len(payload) < 17+4 {
			return nil
		}
		return realKexAlgorithms(readNameList(payload, 17))
	}
	return nil
}

func readNameList(payload []byte, offset int) []string {
	length := int(binary.BigEndian.Uint32(payload[offset : offset+4]))
	start := offset + 4
	if length < 0 || start+length > len(payload) {
		return nil
	}
	field := string(payload[start : start+length])
	if field == "" {
		return nil
	}
	parts := strings.Split(field, ",")
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			names = append(names, part)
		}
	}
	return names
}

const kexMismatchShown = 6

func summarizeNames(names []string) string {
	if len(names) <= kexMismatchShown {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s 等 %d 项", strings.Join(names[:kexMismatchShown], ", "), len(names))
}

type kexMismatchError struct {
	mismatch string
	original error
}

func (e *kexMismatchError) Error() string {
	return "密钥交换协商失败：" + e.mismatch
}

func (e *kexMismatchError) Unwrap() error {
	return e.original
}

func kexCatalog() []string {
	supported := ssh.SupportedAlgorithms().KeyExchanges
	insecure := ssh.InsecureAlgorithms().KeyExchanges
	return append(append([]string(nil), supported...), insecure...)
}

func realKexAlgorithms(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	filtered := make([]string, 0, len(names))
	for _, name := range names {
		switch {
		case name == "ext-info-c", name == "ext-info-s":
			continue
		case strings.HasPrefix(name, "kex-strict-"):
			continue
		}
		filtered = append(filtered, name)
	}
	if len(filtered) == 0 {
		return nil
	}
	return filtered
}

func describeKexMismatch(offered, server []string) string {
	if len(server) == 0 {
		return ""
	}
	offeredSet := make(map[string]struct{}, len(offered))
	for _, name := range offered {
		offeredSet[name] = struct{}{}
	}
	for _, name := range server {
		if _, ok := offeredSet[name]; ok {

			return ""
		}
	}
	detail := fmt.Sprintf("服务端只接受密钥交换算法 [%s]", summarizeNames(server))
	catalog := kexCatalog()
	for _, name := range server {
		for _, allowed := range catalog {
			if name == allowed {
				return detail + fmt.Sprintf("；可在「主机设置 → SSH 握手算法 → 密钥交换」里勾选 %q 后重试", name)
			}
		}
	}
	return detail + "；本版本已实现这些算法，但需要在本机重新生成带该算法的客户端支持（当前构建不可用）"
}
