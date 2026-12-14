package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// noticefCall matches the template literal of a protocol.Noticef call.
var noticefCall = regexp.MustCompile(`Noticef\(("(?:[^"\\]|\\.)*")`)

// serverNoticeTemplates returns every Noticef template in the non-test sources of the server packages, keyed by template with one source position each.
func serverNoticeTemplates(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range []string{"../../pkg/sim", "../../pkg/server", "../../pkg/progression", "../../cmd"} {
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range noticefCall.FindAllSubmatchIndex(src, -1) {
				tpl, err := strconv.Unquote(string(src[m[2]:m[3]]))
				if err != nil {
					t.Errorf("%s: unquote %s: %v", path, src[m[2]:m[3]], err)
					continue
				}
				line := 1 + strings.Count(string(src[:m[0]]), "\n")
				if _, ok := out[tpl]; !ok {
					out[tpl] = path + ":" + strconv.Itoa(line)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s: %v", dir, err)
		}
	}
	if len(out) < 100 {
		t.Fatalf("only %d Noticef templates found; the scan is broken", len(out))
	}
	return out
}

// Every coded notice the server can send has zh-CN and English text, the English text is free of Chinese, and it uses no argument the server does not send.
func TestEveryServerNoticeHasBothLocales(t *testing.T) {
	templates := serverNoticeTemplates(t)
	for tpl, pos := range templates {
		en, ok := noticeCatalog[tpl]
		if !ok {
			t.Errorf("%s: notice %q has no entry in noticeCatalog", pos, tpl)
			continue
		}
		if !hasHan(tpl) {
			t.Errorf("%s: notice template %q is not written in Chinese", pos, tpl)
		}
		if en == "" || hasHan(en) {
			t.Errorf("%s: English text of %q is %q", pos, tpl, en)
		}
		zhVerbs := len(protocol.NoticeVerbs(tpl))
		next := 0
		for _, v := range protocol.NoticeVerbs(en) {
			i := next
			if v.Index > 0 {
				i = v.Index - 1
			}
			if i >= zhVerbs {
				t.Errorf("%s: English text %q of %q uses argument %d, the server sends %d", pos, en, tpl, i+1, zhVerbs)
			}
			next = i + 1
		}
	}
	for tpl := range noticeCatalog {
		if _, ok := templates[tpl]; !ok {
			t.Errorf("noticeCatalog entry %q is not sent by any server source", tpl)
		}
	}
}

// A coded notice renders in the active language: Chinese in zh-CN, no Chinese in en, including nested notices and localized names.
func TestCodedNoticeRendersInBothLocales(t *testing.T) {
	restoreGlobals(t)
	bundle, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	registerDataLocale(bundle)
	cases := []string{
		protocol.Noticef("已购买 %s", "zenith-blade"),
		protocol.Noticef("副本难度：%s", "史诗秘境"),
		protocol.JoinNotices(protocol.Noticef("钥石 +%d 限时完成（+%d）", 4, 1), protocol.Noticef("战利品：%s ×%d", "aether-shard", 3)),
		protocol.Noticef("%s 以%s %d 点赢得 %s ×%d", "Hero", protocol.Noticef("需求"), 87, "aether-shard", 1),
		protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailTooFar, "Hero", 10),
		protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailCancelled, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailPartnerLeft)),
		protocol.ReasonNotice(protocol.ReasonDomainMail, protocol.MailFailRefused, "收件人邮箱已满"),
		protocol.Noticef("使用星露净化药水（+20%% 生命/法力）"),
	}
	for _, raw := range cases {
		setCurrentLocale(localeZhCN)
		zh, ok := renderCodedNotice(raw)
		if !ok || !hasHan(zh) || strings.Contains(zh, "%!") {
			t.Errorf("zh-CN render of %q = %q", raw, zh)
		}
		if got := noticeText(raw); got != zh {
			t.Errorf("noticeText(%q) = %q, want %q", raw, got, zh)
		}
		setCurrentLocale(localeEn)
		en, ok := renderCodedNotice(raw)
		if !ok || en == "" || hasHan(en) || strings.Contains(en, "%!") {
			t.Errorf("en render of %q = %q", raw, en)
		}
	}
	setCurrentLocale(localeEn)
	if got, _ := renderCodedNotice(protocol.Noticef("使用星露净化药水（+20%% 生命/法力）")); !strings.Contains(got, "+20%") || strings.Contains(got, "%%") {
		t.Errorf("percent sign rendered as %q", got)
	}
}

// Every reason text fills at most the arguments its code sends: the en text never uses more verbs than the zh-CN text of the same code.
func TestReasonTextsUseOnlySentArguments(t *testing.T) {
	restoreGlobals(t)
	for _, rc := range protocol.ReasonCodes() {
		ns, k, _ := strings.Cut(rc.Key(), ".")
		setCurrentLocale(localeZhCN)
		zh, _ := lookupLocale(ns, k)
		setCurrentLocale(localeEn)
		en, _ := lookupLocale(ns, k)
		if len(protocol.NoticeVerbs(en)) > len(protocol.NoticeVerbs(zh)) {
			t.Errorf("%s: en %q uses more arguments than zh-CN %q", rc.Key(), en, zh)
		}
	}
}

// The trade, auction, mail and party refusals surface through reason codes, and each reason notice renders without falling back to the generic text.
func TestRefusalReasonNoticesRender(t *testing.T) {
	restoreGlobals(t)
	for _, rc := range protocol.ReasonCodes() {
		switch rc.Domain {
		case protocol.ReasonDomainTrade, protocol.ReasonDomainAuction, protocol.ReasonDomainMail, protocol.ReasonDomainParty, protocol.ReasonDomainGuild, protocol.ReasonDomainLootRoll, protocol.ReasonDomainVendor, protocol.ReasonDomainCraft:
		default:
			continue
		}
		raw := protocol.ReasonNotice(rc.Domain, rc.Code, "Hero", "12")
		for _, lang := range []string{localeZhCN, localeEn} {
			setCurrentLocale(lang)
			got, ok := renderCodedNotice(raw)
			want, _ := lookupLocale("reason", rc.Domain+"."+rc.Name)
			if !ok || got == "" || (want != "" && !strings.HasPrefix(got, strings.SplitN(want, "%", 2)[0])) {
				t.Errorf("%s %s: rendered %q", lang, rc.Key(), got)
			}
		}
	}
}
