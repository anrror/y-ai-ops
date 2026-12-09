// Package redisclient 提供手写 RESP 协议的 Redis 只读客户端。
// 仅允许只读命令白名单，写命令在发送前即被硬阻断（fail-closed）。
package redisclient

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
)

const crlf = "\r\n"

// encodeCommand 按 RESP 数组 + bulk string 规则编码一条命令：
//
//	*<n>\r\n$<len>\r\n<arg>\r\n...
//
// cmd 是命令名，args 是后续参数；两者共同构成数组元素。
func encodeCommand(cmd string, args ...string) []byte {
	all := make([]string, 0, len(args)+1)
	all = append(all, cmd)
	all = append(all, args...)

	buf := make([]byte, 0, 64)
	buf = strconv.AppendInt(append(buf, '*'), int64(len(all)), 10)
	buf = append(buf, crlf...)
	for _, a := range all {
		buf = strconv.AppendInt(append(buf, '$'), int64(len(a)), 10)
		buf = append(buf, crlf...)
		buf = append(buf, a...)
		buf = append(buf, crlf...)
	}
	return buf
}

// ReplyError 是 Redis 错误响应（-ERR ...\r\n）对应的错误类型。
type ReplyError struct {
	msg string
}

// Error 返回 Redis 错误消息原文。
func (e *ReplyError) Error() string {
	return e.msg
}

// readReply 从 r 读取并解码一帧 RESP 响应，返回：
//
//	简单字符串 → string
//	错误       → (*ReplyError)(error)
//	整数       → int64
//	bulk       → string
//	nil bulk   → nil
//	数组       → []any（递归解码；nil 数组 → nil）
func readReply(r *bufio.Reader) (any, error) {
	typ, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	switch typ {
	case '+':
		return readLine(r)
	case '-':
		line, err := readLine(r)
		if err != nil {
			return nil, err
		}
		return nil, &ReplyError{msg: line}
	case ':':
		return readInteger(r)
	case '$':
		return readBulk(r)
	case '*':
		return readArray(r)
	default:
		return nil, fmt.Errorf("redisclient: unknown reply type byte %q", typ)
	}
}

// readLine 读取一行（以 \r\n 结尾）并去掉结尾的 \r\n。
func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	if len(line) < 2 || line[len(line)-2] != '\r' {
		return "", fmt.Errorf("redisclient: malformed line %q", line)
	}
	return line[:len(line)-2], nil
}

func readInteger(r *bufio.Reader) (any, error) {
	line, err := readLine(r)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseInt(line, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("redisclient: invalid integer %q: %w", line, err)
	}
	return n, nil
}

func readBulk(r *bufio.Reader) (any, error) {
	line, err := readLine(r)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseInt(line, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("redisclient: invalid bulk length %q: %w", line, err)
	}
	if n == -1 {
		return nil, nil
	}
	if n < 0 {
		return nil, fmt.Errorf("redisclient: invalid bulk length %d", n)
	}
	// 读 n 字节内容 + 结尾 CRLF。
	buf := make([]byte, n+2)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, fmt.Errorf("redisclient: read bulk string: %w", err)
	}
	if buf[n] != '\r' || buf[n+1] != '\n' {
		return nil, fmt.Errorf("redisclient: bulk string missing CRLF terminator")
	}
	return string(buf[:n]), nil
}

func readArray(r *bufio.Reader) (any, error) {
	line, err := readLine(r)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseInt(line, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("redisclient: invalid array length %q: %w", line, err)
	}
	if n == -1 {
		return nil, nil
	}
	if n < 0 {
		return nil, fmt.Errorf("redisclient: invalid array length %d", n)
	}
	arr := make([]any, 0, n)
	for i := int64(0); i < n; i++ {
		v, err := readReply(r)
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
	}
	return arr, nil
}
