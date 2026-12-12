package protocol

import (
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Coded server notices. A notice the server shows the player (ProfileUpdate.LastNotice, system chat lines, event labels) is built by Noticef from its zh-CN text, which is the message ID of the client's locale tables: the wire carries only a short code derived from that text plus the already formatted arguments, so the client renders the notice from its zh-CN or en table at display time and switching the language re-renders it.
//
// Wire form: NoticePrefix + code, then NoticeArgSep + arg for each argument. Several notices shown as one line are joined with NoticeJoinSep. A notice used as an argument of another notice is nested with NoticeNestSep in place of NoticeArgSep. Text without the prefix is legacy free text from an older server and is shown as sent.
const (
	NoticePrefix  = "@"
	NoticeArgSep  = "\x1f"
	NoticeJoinSep = "\x1e"
	NoticeNestSep = "\x1d"
)

var (
	noticeMu        sync.RWMutex
	noticeTemplates = map[string]string{} // code -> zh-CN template
)

// NoticeCode returns the wire code of a notice template: the base-36 FNV-1a hash of the zh-CN text.
func NoticeCode(template string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(template))
	return strconv.FormatUint(uint64(h.Sum32()), 36)
}

// RegisterNoticeTemplates records templates under their codes so RenderNotice can show them; Noticef registers every template it formats, and the client registers its whole catalog.
func RegisterNoticeTemplates(templates ...string) {
	noticeMu.Lock()
	defer noticeMu.Unlock()
	for _, t := range templates {
		noticeTemplates[NoticeCode(t)] = t
	}
}

// NoticeTemplate returns the zh-CN template registered for code.
func NoticeTemplate(code string) (string, bool) {
	noticeMu.RLock()
	defer noticeMu.RUnlock()
	t, ok := noticeTemplates[code]
	return t, ok
}

// NoticeVerb is one formatting verb of a template: its text (such as "%d" or "%.1f") and the explicit 1-based argument index of a "%[n]d" verb, 0 for the next argument.
type NoticeVerb struct {
	Start, End int // byte range of the verb in the template
	Spec       string
	Index      int
}

// NoticeVerbs lists the formatting verbs of a template in order; "%%" is a literal percent sign and not a verb.
func NoticeVerbs(template string) []NoticeVerb {
	var out []NoticeVerb
	for i := 0; i < len(template); i++ {
		if template[i] != '%' {
			continue
		}
		if i+1 < len(template) && template[i+1] == '%' {
			i++
			continue
		}
		j := i + 1
		idx := 0
		if j < len(template) && template[j] == '[' {
			k := strings.IndexByte(template[j:], ']')
			if k > 0 {
				idx, _ = strconv.Atoi(template[j+1 : j+k])
				j += k + 1
			}
		}
		specStart := j
		for j < len(template) && strings.IndexByte("+-# 0123456789.", template[j]) >= 0 {
			j++
		}
		if j >= len(template) {
			break
		}
		spec := "%" + template[specStart:j+1]
		out = append(out, NoticeVerb{Start: i, End: j + 1, Spec: spec, Index: idx})
		i = j
	}
	return out
}

// Noticef builds a coded notice from its zh-CN template and arguments. Each argument is formatted with its verb of the template here, so the client only substitutes text; an argument that is itself a coded notice (or an error carrying one) is nested and localized too. The result fits MaxNoticeLen: the longest arguments are shortened first.
func Noticef(template string, args ...any) string {
	RegisterNoticeTemplates(template)
	verbs := NoticeVerbs(template)
	parts := make([]string, len(verbs))
	for i, v := range verbs {
		if i >= len(args) {
			break
		}
		parts[i] = noticeArg(v.Spec, args[i])
	}
	return encodeNotice(NoticeCode(template), parts, MaxNoticeLen)
}

func noticeArg(spec string, arg any) string {
	if err, ok := arg.(error); ok {
		arg = err.Error()
	}
	if s, ok := arg.(string); ok {
		if IsCodedNotice(s) {
			// Nested notice: one level deep, joined notices become one.
			s = strings.ReplaceAll(s, NoticeJoinSep, " ")
			s = strings.ReplaceAll(s, NoticeNestSep, " ")
			return strings.ReplaceAll(s, NoticeArgSep, NoticeNestSep)
		}
		return stripNoticeSeps(fmt.Sprintf(spec, s))
	}
	return stripNoticeSeps(fmt.Sprintf(spec, arg))
}

func stripNoticeSeps(s string) string {
	if !strings.ContainsAny(s, NoticeArgSep+NoticeJoinSep+NoticeNestSep) {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case 0x1d, 0x1e, 0x1f:
			return ' '
		}
		return r
	}, s)
}

func encodeNotice(code string, args []string, limit int) string {
	size := len(NoticePrefix) + len(code)
	for _, a := range args {
		size += len(NoticeArgSep) + len(a)
	}
	for size > limit {
		longest := -1
		for i, a := range args {
			if longest < 0 || len(a) > len(args[longest]) {
				longest = i
			}
		}
		if longest < 0 || args[longest] == "" {
			break
		}
		a := args[longest]
		cut := max(0, len(a)-(size-limit))
		for cut > 0 && !utf8.RuneStart(a[cut]) {
			cut--
		}
		size -= len(a) - cut
		args[longest] = a[:cut]
	}
	var b strings.Builder
	b.WriteString(NoticePrefix)
	b.WriteString(code)
	for _, a := range args {
		b.WriteString(NoticeArgSep)
		b.WriteString(a)
	}
	return b.String()
}

// JoinNotices joins notices shown as one line (the client separates them with " · "). Empty parts are skipped, and trailing parts that do not fit MaxNoticeLen are dropped.
func JoinNotices(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		next := p
		if out != "" {
			next = out + NoticeJoinSep + p
		}
		if len(next) > MaxNoticeLen && out != "" {
			break
		}
		out = next
	}
	return out
}

// IsCodedNotice reports whether s is a coded notice (as opposed to legacy free text).
func IsCodedNotice(s string) bool {
	if !strings.HasPrefix(s, NoticePrefix) || len(s) < 2 {
		return false
	}
	c := s[1]
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z')
}

// NoticePart is one decoded notice: its code and formatted arguments. A nested argument is itself a coded notice (IsCodedNotice) using NoticeArgSep again after decoding.
type NoticePart struct {
	Code string
	Args []string
}

// DecodeNotice splits a coded notice into its parts; ok is false for free text.
func DecodeNotice(s string) (parts []NoticePart, ok bool) {
	if !IsCodedNotice(s) {
		return nil, false
	}
	for _, seg := range strings.Split(s, NoticeJoinSep) {
		if !IsCodedNotice(seg) {
			parts = append(parts, NoticePart{Args: []string{seg}})
			continue
		}
		fields := strings.Split(seg[len(NoticePrefix):], NoticeArgSep)
		p := NoticePart{Code: fields[0], Args: fields[1:]}
		for i, a := range p.Args {
			if IsCodedNotice(a) {
				p.Args[i] = strings.ReplaceAll(a, NoticeNestSep, NoticeArgSep)
			}
		}
		parts = append(parts, p)
	}
	return parts, true
}

// FillNoticeTemplate substitutes args into the verbs of template in order (or by "%[n]" index) and turns "%%" into "%".
func FillNoticeTemplate(template string, args []string) string {
	verbs := NoticeVerbs(template)
	var b strings.Builder
	last := 0
	next := 0
	for _, v := range verbs {
		b.WriteString(strings.ReplaceAll(template[last:v.Start], "%%", "%"))
		i := next
		if v.Index > 0 {
			i = v.Index - 1
		}
		if i >= 0 && i < len(args) {
			b.WriteString(args[i])
		}
		next = i + 1
		last = v.End
	}
	b.WriteString(strings.ReplaceAll(template[last:], "%%", "%"))
	return b.String()
}

// RenderNotice renders a notice in zh-CN with the templates this process knows (server logs, operator tools and tests); free text is returned unchanged and unknown codes show their arguments.
func RenderNotice(s string) string {
	parts, ok := DecodeNotice(s)
	if !ok {
		return s
	}
	out := make([]string, len(parts))
	for i, p := range parts {
		args := make([]string, len(p.Args))
		for j, a := range p.Args {
			args[j] = RenderNotice(a)
		}
		if p.Code == "" {
			out[i] = strings.Join(args, " ")
			continue
		}
		if t, ok := NoticeTemplate(p.Code); ok {
			out[i] = FillNoticeTemplate(t, args)
		} else {
			out[i] = strings.Join(args, " ")
		}
	}
	return strings.Join(out, " · ")
}

// NoticeCodeOf returns the code of the first part of a coded notice, "" for free text.
func NoticeCodeOf(s string) string {
	parts, ok := DecodeNotice(s)
	if !ok || len(parts) == 0 {
		return ""
	}
	return parts[0].Code
}

// noticeError is an error whose message is a coded notice, so a refusal returned through error values reaches the player localized.
type noticeError struct{ msg string }

func (e *noticeError) Error() string { return e.msg }

// NoticeError returns an error carrying the coded notice Noticef(template, args...). Its Error() is the coded form; use RenderNotice for logs.
func NoticeError(template string, args ...any) error {
	return &noticeError{msg: Noticef(template, args...)}
}

// IsNoticeError reports whether err (or an error it wraps) carries a coded notice.
func IsNoticeError(err error) bool {
	var ne *noticeError
	return errors.As(err, &ne)
}
