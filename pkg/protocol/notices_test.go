package protocol

import (
	"errors"
	"strings"
	"testing"
)

func TestNoticefEncodesCodeAndFormattedArgs(t *testing.T) {
	got := Noticef("存入仓库：%s ×%d（%.1f 秒）", "Zenith Blade", 3, 2.25)
	parts, ok := DecodeNotice(got)
	if !ok || len(parts) != 1 {
		t.Fatalf("DecodeNotice(%q) = %+v, %v", got, parts, ok)
	}
	if parts[0].Code != NoticeCode("存入仓库：%s ×%d（%.1f 秒）") {
		t.Fatalf("code %q", parts[0].Code)
	}
	if a := parts[0].Args; len(a) != 3 || a[0] != "Zenith Blade" || a[1] != "3" || a[2] != "2.2" && a[2] != "2.3" {
		t.Fatalf("args %q", a)
	}
	if r := RenderNotice(got); !strings.HasPrefix(r, "存入仓库：Zenith Blade ×3（2.") {
		t.Fatalf("RenderNotice = %q", r)
	}
}

func TestNoticeVerbsAndFill(t *testing.T) {
	tpl := "100%% %[2]s then %s, %+d"
	if v := NoticeVerbs(tpl); len(v) != 3 || v[0].Index != 2 || v[2].Spec != "%+d" {
		t.Fatalf("NoticeVerbs = %+v", v)
	}
	if got := FillNoticeTemplate("%[2]s / %[1]s", []string{"a", "b"}); got != "b / a" {
		t.Fatalf("indexed fill = %q", got)
	}
	if got := FillNoticeTemplate("100%% %s", []string{"x"}); got != "100% x" {
		t.Fatalf("fill = %q", got)
	}
}

func TestNoticeNestingJoiningAndErrors(t *testing.T) {
	inner := Noticef("你已阵亡，无法交易")
	outer := Noticef("交易已取消：%s", inner)
	parts, _ := DecodeNotice(outer)
	if len(parts[0].Args) != 1 || !IsCodedNotice(parts[0].Args[0]) {
		t.Fatalf("nested arg %q", parts[0].Args)
	}
	if r := RenderNotice(outer); r != "交易已取消：你已阵亡，无法交易" {
		t.Fatalf("RenderNotice(nested) = %q", r)
	}
	joined := JoinNotices(Noticef("掉落：%s", "a"), "", Noticef("任务完成：%s", "b"))
	if p, _ := DecodeNotice(joined); len(p) != 2 {
		t.Fatalf("joined parts = %+v", p)
	}
	if RenderNotice(joined) != "掉落：a · 任务完成：b" {
		t.Fatalf("RenderNotice(joined) = %q", RenderNotice(joined))
	}
	err := NoticeError("该邮件已不存在")
	if !IsNoticeError(err) || !IsNoticeError(errors.Join(errors.New("x"), err)) {
		t.Fatal("IsNoticeError")
	}
	if Noticef("%s", err) != Noticef("%s", err.Error()) {
		t.Fatal("an error argument nests like its message")
	}
	if IsCodedNotice("@") || IsCodedNotice("free text") || IsCodedNotice("@ hi") {
		t.Fatal("free text must not decode")
	}
	if RenderNotice("legacy text") != "legacy text" {
		t.Fatal("free text renders as sent")
	}
}

// A notice always fits the wire limit: long arguments are shortened on rune boundaries.
func TestNoticeFitsWireLimit(t *testing.T) {
	long := strings.Repeat("长", 80)
	got := Noticef("已上架：%s ×%d", long, 7)
	if len(got) > MaxNoticeLen {
		t.Fatalf("len %d > %d", len(got), MaxNoticeLen)
	}
	parts, ok := DecodeNotice(got)
	if !ok || parts[0].Args[1] != "7" || !strings.HasPrefix(long, parts[0].Args[0]) {
		t.Fatalf("parts %+v", parts)
	}
	for _, r := range parts[0].Args[0] {
		if r != '长' {
			t.Fatalf("argument cut inside a rune: %q", parts[0].Args[0])
		}
	}
	if got := Noticef("a %s", "x"+NoticeArgSep+"y"); len(strings.Split(got, NoticeArgSep)) != 2 {
		t.Fatalf("separator inside an argument must be stripped: %q", got)
	}
}
