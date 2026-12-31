package nlu

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	ErrInvalidAmount = errors.New("金额格式非法")
	yuanCleanRe      = regexp.MustCompile(`[¥￥,\s元块]`)
	yuanFormatRe     = regexp.MustCompile(`^(-)?(\d+)(?:\.(\d{1,2}))?$`)
)

// ParseYuanToCents parses decimal yuan strings strictly via integer arithmetic (zero float error).
func ParseYuanToCents(input string) (int64, error) {
	s := yuanCleanRe.ReplaceAllString(strings.TrimSpace(input), "")
	if s == "" {
		return 0, ErrInvalidAmount
	}
	m := yuanFormatRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("%w: %s", ErrInvalidAmount, input)
	}
	yuan, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return 0, err
	}
	fenStr := m[3]
	for len(fenStr) < 2 {
		fenStr += "0"
	}
	fen, err := strconv.ParseInt(fenStr, 10, 64)
	if err != nil {
		return 0, err
	}
	total := yuan*100 + fen
	if m[1] == "-" {
		total = -total
	}
	return total, nil
}

// FormatCents formats integer cents into human-readable "¥1,234.56".
func FormatCents(cents int64) string {
	neg := cents < 0
	abs := cents
	if neg {
		abs = -abs
	}
	yuan := abs / 100
	fen := abs % 100
	ys := strconv.FormatInt(yuan, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	b.WriteString("¥")
	for i := 0; i < len(ys); i++ {
		if i > 0 && (len(ys)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(ys[i])
	}
	b.WriteByte('.')
	if fen < 10 {
		b.WriteByte('0')
	}
	b.WriteString(strconv.FormatInt(fen, 10))
	return b.String()
}
