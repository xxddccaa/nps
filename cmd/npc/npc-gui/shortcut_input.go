package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// quickCommandPrefix is how the nps web console starts the text it Base64-encodes.
const quickCommandPrefix = "nps:"

// AddShortcutResult carries the stored entry and a non-fatal notice for the UI.
type AddShortcutResult struct {
	Shortcut ShortClient `json:"shortcut"`
	Warning  string      `json:"warning"`
}

// validateServerAddr checks host:port and returns the trimmed address. It rejects what a dialer would
// only fail on later with a confusing message, and what would corrupt the addr|key client id.
func validateServerAddr(input string) (string, error) {
	addr := strings.TrimSpace(input)
	if addr == "" {
		return "", errors.New("请填写连接地址，格式为 主机:端口")
	}
	if strings.ContainsFunc(addr, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '|' }) {
		return "", errors.New("连接地址不能包含空白字符或竖线")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		if strings.Contains(err.Error(), "missing port") {
			return "", errors.New("连接地址缺少端口，格式为 主机:端口")
		}
		return "", errors.New("连接地址格式不正确，格式为 主机:端口（IPv6 需写成 [地址]:端口）")
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 || strings.TrimLeft(port, "0123456789") != "" {
		return "", errors.New("端口必须是 1 到 65535 之间的数字")
	}
	if !validHost(host) {
		return "", errors.New("主机必须是有效的域名或 IP 地址")
	}
	return addr, nil
}

func validHost(host string) bool {
	if host == "" {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return !strings.Contains(host, "%")
	}
	if strings.Contains(host, ":") || len(host) > 253 {
		return false
	}
	if strings.Trim(host, "0123456789.") == "" {
		// Dotted digits that are not a valid IPv4 address are a typo, not a hostname.
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || utf8.RuneCountInString(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
				return false
			}
		}
	}
	return true
}

// normalizeShortcut trims and validates user-entered fields and drops runtime-only ones.
func normalizeShortcut(input ShortClient) (ShortClient, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return ShortClient{}, errors.New("请填写名称")
	}
	addr, err := validateServerAddr(input.Addr)
	if err != nil {
		return ShortClient{}, err
	}
	key := strings.TrimSpace(input.Key)
	if key == "" {
		return ShortClient{}, errors.New("请填写密钥")
	}
	if strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '|' }) {
		return ShortClient{}, errors.New("密钥不能包含空白字符或竖线")
	}
	return ShortClient{Name: name, Addr: addr, Key: key, TLS: input.TLS}, nil
}

// decodeQuickCommand accepts the plain "nps:" text and Base64 in any of the four alphabets and
// padding variants. Whitespace inside Base64 is dropped because commands get wrapped when pasted
// from chat or e-mail.
func decodeQuickCommand(input string) (string, error) {
	text := strings.TrimSpace(input)
	if text == "" {
		return "", errors.New("请输入快捷启动命令")
	}
	if strings.HasPrefix(text, quickCommandPrefix) {
		return text, nil
	}
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err := encoding.DecodeString(compact)
		if err != nil {
			continue
		}
		if !utf8.Valid(decoded) || !strings.HasPrefix(string(decoded), quickCommandPrefix) {
			return "", errors.New("快捷启动命令内容不正确：解码后应以 nps: 开头，请从服务端“客户端列表”重新复制")
		}
		return string(decoded), nil
	}
	return "", errors.New("快捷启动命令不是有效的 Base64，请从服务端“客户端列表”重新复制完整命令")
}

// parseQuickCommand turns "nps:name|addr|key|tls" into a shortcut. Fields are read from the right
// because the server does not escape the name, which may itself contain "|".
func parseQuickCommand(input string) (ShortClient, error) {
	payload, err := decodeQuickCommand(input)
	if err != nil {
		return ShortClient{}, err
	}
	parts := strings.Split(strings.TrimPrefix(payload, quickCommandPrefix), "|")
	if len(parts) < 4 {
		return ShortClient{}, errors.New("快捷启动命令缺少字段，应为 名称|地址|密钥|TLS")
	}
	count := len(parts)
	name := strings.TrimSpace(strings.Join(parts[:count-3], "|"))
	addr, key, tlsFlag := parts[count-3], parts[count-2], strings.ToLower(strings.TrimSpace(parts[count-1]))
	var useTLS bool
	switch tlsFlag {
	case "true":
		useTLS = true
	case "false":
	default:
		return ShortClient{}, fmt.Errorf("快捷启动命令中的 TLS 标志必须是 true 或 false，实际为 %q", tlsFlag)
	}
	if name == "" {
		name = strings.TrimSpace(addr)
	}
	return normalizeShortcut(ShortClient{Name: name, Addr: addr, Key: key, TLS: useTLS})
}

// sameKeyWarning names the other client sharing the key; the key itself is never repeated.
func sameKeyWarning(shortcuts []ShortClient, candidate ShortClient, skip int) string {
	for index, existing := range shortcuts {
		if index != skip && existing.Key == candidate.Key && existing.Addr != candidate.Addr {
			return fmt.Sprintf("该密钥已被客户端“%s”(%s)使用，同一密钥通常只对应一台服务端，请确认地址没有填错", existing.Name, existing.Addr)
		}
	}
	return ""
}

func clientID(shortcut ShortClient) string { return shortcut.Addr + "|" + shortcut.Key }
