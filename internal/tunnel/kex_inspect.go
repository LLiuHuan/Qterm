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

type serverKexInit struct {
	KeyExchanges []string
	HostKeys     []string
	Ciphers      []string
	MACs         []string
}

func parseServerKexInit(raw []byte) *serverKexInit {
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

		lists := make([][]string, 10)
		offset := 17
		for index := range lists {
			names, next, ok := readNameListAt(payload, offset)
			if !ok {

				return nil
			}
			lists[index] = names
			offset = next
		}
		return &serverKexInit{
			KeyExchanges: realKexAlgorithms(lists[0]),
			HostKeys:     lists[1],
			Ciphers:      lists[2],
			MACs:         lists[4],
		}
	}
	return nil
}

func serverKexAlgorithms(raw []byte) []string {
	if init := parseServerKexInit(raw); init != nil {
		return init.KeyExchanges
	}
	return nil
}

func readNameListAt(payload []byte, offset int) ([]string, int, bool) {
	if offset < 0 || offset+4 > len(payload) {
		return nil, offset, false
	}
	length := int(binary.BigEndian.Uint32(payload[offset : offset+4]))
	start := offset + 4
	if length < 0 || start+length > len(payload) {
		return nil, offset, false
	}
	next := start + length
	field := string(payload[start:next])
	if field == "" {
		return nil, next, true
	}
	parts := strings.Split(field, ",")
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			names = append(names, part)
		}
	}
	return names, next, true
}

func readNameList(payload []byte, offset int) []string {
	names, _, _ := readNameListAt(payload, offset)
	return names
}

const kexMismatchShown = 6

func summarizeNames(names []string) string {
	if len(names) <= kexMismatchShown {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s 等 %d 项", strings.Join(names[:kexMismatchShown], ", "), len(names))
}

type handshakeMismatchError struct {
	mismatch string
	original error
}

func (e *handshakeMismatchError) Error() string {
	return "SSH 算法协商失败：" + e.mismatch
}

func (e *handshakeMismatchError) Unwrap() error {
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
			if name != allowed {
				continue
			}
			if containsAlgorithm(ssh.InsecureAlgorithms().KeyExchanges, name) && !LegacyAlgorithmsEnabled() {

				return detail + fmt.Sprintf(
					"；可在「主机设置 → SSH 握手算法 → 密钥交换」里勾选 %q，或打开「设置 → 应用 → 兼容性 → 兼容旧设备算法」后重试",
					name,
				)
			}
			return detail + fmt.Sprintf("；可在「主机设置 → SSH 握手算法 → 密钥交换」里勾选 %q 后重试", name)
		}
	}

	return detail + "；这些算法在当前版本的 SSH 库（golang.org/x/crypto）里未实现，勾选白名单也无法启用" +
		"——请升级 Qterm 或改用支持该算法的其它客户端连接这台设备"
}

func describeHandshakeFailure(
	capture *kexCaptureConn,
	config *ssh.ClientConfig,
	handshakeErr error,
) (detail string, wrapped error) {
	if config == nil {
		return "", nil
	}
	server := parseServerKexInit(capture.captured())
	if server == nil {
		return "", nil
	}
	offer := handshakeOffer{
		KeyExchanges: config.KeyExchanges,
		HostKeys:     config.HostKeyAlgorithms,
		Ciphers:      offeredCiphers(config.Ciphers),
		MACs:         offeredMACs(config.MACs),
	}
	mismatch := describeHandshakeMismatch(offer, server)
	if mismatch == "" {
		return "", nil
	}
	return mismatch, &handshakeMismatchError{mismatch: mismatch, original: handshakeErr}
}

func containsAlgorithm(names []string, target string) bool {
	for _, name := range names {
		if name == target {
			return true
		}
	}
	return false
}

type handshakeOffer struct {
	KeyExchanges []string
	HostKeys     []string
	Ciphers      []string
	MACs         []string
}

func offeredCiphers(configured []string) []string {
	if len(configured) > 0 {
		return configured
	}
	return ssh.SupportedAlgorithms().Ciphers
}

func offeredMACs(configured []string) []string {
	if len(configured) > 0 {
		return configured
	}
	return ssh.SupportedAlgorithms().MACs
}

func noCommonAlgorithm(offered, server []string) bool {
	if len(server) == 0 {
		return false
	}
	set := make(map[string]struct{}, len(offered))
	for _, name := range offered {
		set[name] = struct{}{}
	}
	for _, name := range server {
		if _, ok := set[name]; ok {
			return false
		}
	}
	return true
}

func describeHandshakeMismatch(offer handshakeOffer, server *serverKexInit) string {
	if server == nil {
		return ""
	}

	if detail := describeKexMismatch(offer.KeyExchanges, server.KeyExchanges); detail != "" {
		return detail
	}
	if noCommonAlgorithm(offer.HostKeys, server.HostKeys) {
		return describeHostKeyMismatch(offer.HostKeys, server.HostKeys)
	}
	if noCommonAlgorithm(offer.Ciphers, server.Ciphers) {
		return describeAlgorithmMismatch(
			"对称加密", "对称加密算法", server.Ciphers,
			ssh.SupportedAlgorithms().Ciphers, ssh.InsecureAlgorithms().Ciphers,
		)
	}
	if noCommonAlgorithm(offer.MACs, server.MACs) {
		return describeAlgorithmMismatch(
			"消息认证", "消息认证算法", server.MACs,
			ssh.SupportedAlgorithms().MACs, ssh.InsecureAlgorithms().MACs,
		)
	}
	return ""
}

var dsaHostKeyAlgorithms = []string{"ssh-dss", "ssh-dss-cert-v01@openssh.com"}

func describeHostKeyMismatch(offered, server []string) string {
	if len(server) == 0 {
		return ""
	}
	detail := fmt.Sprintf("服务端只接受主机密钥算法 [%s]", summarizeNames(server))
	supported := ssh.SupportedAlgorithms().HostKeys
	insecure := ssh.InsecureAlgorithms().HostKeys
	catalog := append(append([]string(nil), supported...), insecure...)
	for _, name := range server {
		if !containsAlgorithm(catalog, name) {
			continue
		}
		if containsAlgorithm(insecure, name) && !LegacyAlgorithmsEnabled() {
			return detail + fmt.Sprintf(
				"；可在「主机设置 → SSH 握手算法 → 主机密钥算法」里勾选 %q，或打开「设置 → 应用 → 兼容性 → 兼容旧设备算法」后重试",
				name,
			)
		}
		return detail + fmt.Sprintf("；可在「主机设置 → SSH 握手算法 → 主机密钥算法」里勾选 %q 后重试", name)
	}
	for _, name := range server {
		if containsAlgorithm(dsaHostKeyAlgorithms, name) {
			return detail + "；DSA（ssh-dss）主机密钥在当前版本的 SSH 库（golang.org/x/crypto）中已被移除，" +
				"勾选白名单也无法启用——请在该设备上启用 RSA/ECDSA 主机密钥，或改用系统 ssh / OpenSSH 兼容客户端连接"
		}
	}
	return detail + "；这些主机密钥算法在当前版本的 SSH 库（golang.org/x/crypto）里未实现，勾选白名单也无法启用" +
		"——请升级 Qterm 或改用支持该算法的其它客户端连接这台设备"
}

func describeAlgorithmMismatch(kind, setting string, server, supported, insecure []string) string {
	if len(server) == 0 {
		return ""
	}
	detail := fmt.Sprintf("服务端只接受%s算法 [%s]", kind, summarizeNames(server))
	catalog := append(append([]string(nil), supported...), insecure...)
	for _, name := range server {
		if !containsAlgorithm(catalog, name) {
			continue
		}
		if containsAlgorithm(insecure, name) && !LegacyAlgorithmsEnabled() {
			return detail + fmt.Sprintf(
				"；可在「主机设置 → SSH 握手算法 → %s」里勾选 %q，或打开「设置 → 应用 → 兼容性 → 兼容旧设备算法」后重试",
				setting, name,
			)
		}
		return detail + fmt.Sprintf("；可在「主机设置 → SSH 握手算法 → %s」里勾选 %q 后重试", setting, name)
	}
	return detail + fmt.Sprintf(
		"；这些%s算法在当前版本的 SSH 库（golang.org/x/crypto）里未实现，勾选白名单也无法启用"+
			"——请升级 Qterm 或改用支持该算法的其它客户端连接这台设备",
		kind,
	)
}
