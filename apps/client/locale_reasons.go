package main

import (
	"errors"
	"net/url"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// reasonText is the localized message of a server reason code (protocol.ReasonCodes). Codes this client does not know fall back to the server's own text, then to the domain's generic message, so no refusal is ever shown blank.
func reasonText(domain string, code uint8, serverText string) string {
	if r, ok := protocol.LookupReason(domain, code); ok {
		if s, found := lookupLocale("reason", domain+"."+r.Name); found {
			return s
		}
	}
	if serverText != "" {
		return zhNotice(serverText)
	}
	return tr("reason." + domain + ".generic")
}

// joinRejectText localizes a MsgJoinReject. Bans and kicks carry an operator-written reason, which is appended as is; a generic code shows the server's text because it describes a case without its own code.
func joinRejectText(rej protocol.JoinReject) string {
	switch rej.Code {
	case protocol.JoinRejectGeneric:
		if rej.Reason != "" {
			return rej.Reason
		}
	case protocol.JoinRejectBanned, protocol.JoinRejectKicked:
		base := reasonText(protocol.ReasonDomainJoin, rej.Code, "")
		if detail := operatorReason(rej.Reason); detail != "" {
			return base + tr("reason.detail", detail)
		}
		return base
	}
	return reasonText(protocol.ReasonDomainJoin, rej.Code, rej.Reason)
}

// operatorReason extracts the operator's ban reason from the server's "…封禁（reason）" text, or returns the whole text for a kick.
func operatorReason(text string) string {
	open, close := "（", "）"
	i := strings.LastIndex(text, open)
	j := strings.LastIndex(text, close)
	if i >= 0 && j > i {
		return text[i+len(open) : j]
	}
	return text
}

// authErrorText localizes an account-service failure: API error codes and validation rules through the reason.auth and authdetail namespaces, unreachable services and anything else through generic messages.
func authErrorText(err error) string {
	if err == nil {
		return ""
	}
	var ve *auth.ValidationError
	if errors.As(err, &ve) && ve.Detail != "" {
		if s, ok := lookupLocale("authdetail", ve.Detail); ok {
			return s
		}
	}
	var apiErr *auth.APIError
	if errors.As(err, &apiErr) && apiErr.Code != "" {
		if s, ok := lookupLocale("reason", "auth."+apiErr.Code); ok {
			return s
		}
		if apiErr.Message != "" {
			return apiErr.Message
		}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return tr("reason.net.unreachable")
	}
	return tr("reason.auth.internal")
}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"reason.detail": "：%s",

		"reason.cast.generic":         "无法施放",
		"reason.cast.out-of-range":    "目标超出射程",
		"reason.cast.line-of-sight":   "视线被地形阻挡",
		"reason.cast.cooldown":        "技能冷却中",
		"reason.cast.global-cooldown": "公共冷却中",
		"reason.cast.no-mana":         "法力不足",
		"reason.cast.no-energy":       "元素能量不足",
		"reason.cast.dead":            "阵亡状态下无法施法",
		"reason.cast.stunned":         "昏迷中，无法行动",
		"reason.cast.silenced":        "沉默中，无法施法",
		"reason.cast.invalid-target":  "无效的目标",
		"reason.cast.safe-zone":       "安全区内禁止攻击",
		"reason.cast.potion-cooldown": "药水冷却中",

		"reason.join.generic":          "登录被拒绝",
		"reason.join.name-online":      "该角色仍在线（或正在下线保存），请稍后再试",
		"reason.join.server-full":      "服务器已满或正在维护，请稍后再试",
		"reason.join.rate-limited":     "登录过于频繁，请稍后再试",
		"reason.join.banned":           "账号已被封禁",
		"reason.join.auth-failed":      "账号凭证验证失败，请重新登录",
		"reason.join.version-mismatch": "客户端版本与服务器不一致，请更新客户端",
		"reason.join.invalid-name":     "角色名无效",
		"reason.join.session-in-use":   "当前连接已登录其他角色，切换角色请重新连接",
		"reason.join.save-unreadable":  "角色存档读取失败或已损坏，已阻止登录以保护存档",
		"reason.join.kicked":           "已被管理员移出服务器",
		"reason.join.client-too-old":   "客户端版本过旧，请更新客户端",
		"reason.join.client-too-new":   "客户端版本比服务器新，请等待服务器更新",
		"reason.join.afk":              "长时间未操作，已断开连接（进度已保存）",
		"reason.join.cheat-kick":       "多次检测到异常操作，暂时禁止登录",

		"reason.instancequeue.none": "已离开副本排队",
		"reason.instancequeue.full": "副本房间已满，正在排队",

		"reason.auth.account_banned":      "账号已封禁，无法创建角色",
		"reason.auth.account_exists":      "该账号已被注册",
		"reason.auth.account_locked":      "该账号密码错误次数过多，请稍后再试",
		"reason.auth.accounts_disabled":   "该服务器未启用账号系统，无需登录",
		"reason.auth.confirm_mismatch":    "请输入要删除的角色名以确认删除",
		"reason.auth.internal":            "账号服务出错，请稍后再试",
		"reason.auth.invalid_account":     "账号格式不正确",
		"reason.auth.invalid_class":       "职业不存在",
		"reason.auth.invalid_credentials": "账号或密码错误",
		"reason.auth.invalid_json":        "请求格式错误",
		"reason.auth.invalid_name":        "角色名无效",
		"reason.auth.invalid_password":    "密码格式不正确",
		"reason.auth.method_not_allowed":  "请求方法不受支持",
		"reason.auth.name_length":         "角色名长度不符合要求",
		"reason.auth.name_profanity":      "角色名包含不当用语",
		"reason.auth.name_reserved":       "该角色名为保留名称",
		"reason.auth.name_script":         "角色名只能使用中文、日文假名、英文字母和数字",
		"reason.auth.name_taken":          "该角色名已被占用",
		"reason.auth.not_found":           "角色不存在",
		"reason.auth.online":              "角色在线中，请先下线再操作",
		"reason.auth.rate_limited":        "尝试过于频繁，请稍后再试",
		"reason.auth.register_limited":    "该网络注册账号过于频繁，请稍后再试",
		"reason.auth.roster_full":         "角色数量已达上限（每个账号最多 8 个）",
		"reason.auth.same_password":       "新密码不能与当前密码相同",
		"reason.auth.unauthorized":        "登录已失效，请重新登录",
		"reason.auth.unsupported":         "该服务器不支持此操作",
		"reason.net.unreachable":          "无法连接账号服务，请检查服务器地址",

		"authdetail.account-length":  "账号长度需为 3-64 个字符",
		"authdetail.account-charset": "账号只能包含字母、数字和 . _ - @ +",
		"authdetail.password-length": "密码长度需为 8-72 个字节",
		"authdetail.name-empty":      "角色名不能为空",
		"authdetail.name-too-long":   "角色名过长（最多 32 字节，约 10 个汉字）",
		"authdetail.name-charset":    "角色名包含非法字符",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"reason.detail": ": %s",

		"reason.cast.generic":         "Cannot cast",
		"reason.cast.out-of-range":    "Target out of range",
		"reason.cast.line-of-sight":   "Target not in line of sight",
		"reason.cast.cooldown":        "Ability on cooldown",
		"reason.cast.global-cooldown": "Global cooldown",
		"reason.cast.no-mana":         "Not enough mana",
		"reason.cast.no-energy":       "Not enough elemental energy",
		"reason.cast.dead":            "You are dead",
		"reason.cast.stunned":         "You are stunned",
		"reason.cast.silenced":        "You are silenced",
		"reason.cast.invalid-target":  "Invalid target",
		"reason.cast.safe-zone":       "No fighting in the safe zone",
		"reason.cast.potion-cooldown": "Potion on cooldown",

		"reason.join.generic":          "Login refused",
		"reason.join.name-online":      "This character is still online (or saving); try again shortly",
		"reason.join.server-full":      "The server is full or in maintenance; try again later",
		"reason.join.rate-limited":     "Too many login attempts; try again later",
		"reason.join.banned":           "This account is banned",
		"reason.join.auth-failed":      "Your credentials were refused; please log in again",
		"reason.join.version-mismatch": "Your client version does not match the server; please update",
		"reason.join.invalid-name":     "Invalid character name",
		"reason.join.session-in-use":   "This connection is logged in with another character; reconnect to switch",
		"reason.join.save-unreadable":  "The character save could not be read; login was blocked to protect it",
		"reason.join.kicked":           "You were removed from the server by an operator",
		"reason.join.client-too-old":   "Your client is too old; please update the game",
		"reason.join.client-too-new":   "Your client is newer than the server; wait for the server update",
		"reason.join.afk":              "Disconnected for being away too long (progress saved)",
		"reason.join.cheat-kick":       "Repeated anti-cheat violations; login is locked for a short while",

		"reason.instancequeue.none": "Left the dungeon queue",
		"reason.instancequeue.full": "All dungeon instances are full; you are queued",

		"reason.auth.account_banned":      "This account is banned and cannot create characters",
		"reason.auth.account_exists":      "That account name is already registered",
		"reason.auth.account_locked":      "Too many wrong passwords; try again later",
		"reason.auth.accounts_disabled":   "This server has no accounts; no login needed",
		"reason.auth.confirm_mismatch":    "Type the character name to confirm deletion",
		"reason.auth.internal":            "The account service failed; try again later",
		"reason.auth.invalid_account":     "Invalid account name",
		"reason.auth.invalid_class":       "Unknown class",
		"reason.auth.invalid_credentials": "Wrong account name or password",
		"reason.auth.invalid_json":        "Malformed request",
		"reason.auth.invalid_name":        "Invalid character name",
		"reason.auth.invalid_password":    "Invalid password",
		"reason.auth.method_not_allowed":  "Request method not supported",
		"reason.auth.name_length":         "Character name has the wrong length",
		"reason.auth.name_profanity":      "Character name contains inappropriate words",
		"reason.auth.name_reserved":       "That character name is reserved",
		"reason.auth.name_script":         "Names may use Chinese, Japanese kana, Latin letters and digits only",
		"reason.auth.name_taken":          "That character name is taken",
		"reason.auth.not_found":           "Character not found",
		"reason.auth.online":              "The character is online; log it out first",
		"reason.auth.rate_limited":        "Too many attempts; try again later",
		"reason.auth.register_limited":    "Too many registrations from this network; try again later",
		"reason.auth.roster_full":         "Character limit reached (8 per account)",
		"reason.auth.same_password":       "The new password must differ from the current one",
		"reason.auth.unauthorized":        "Your session expired; please log in again",
		"reason.auth.unsupported":         "This server does not support that",
		"reason.net.unreachable":          "Cannot reach the account service; check the server address",

		"authdetail.account-length":  "Account names are 3-64 characters",
		"authdetail.account-charset": "Account names may use letters, digits and . _ - @ +",
		"authdetail.password-length": "Passwords are 8-72 bytes",
		"authdetail.name-empty":      "Enter a character name",
		"authdetail.name-too-long":   "Character name too long (32 bytes max)",
		"authdetail.name-charset":    "Character name contains invalid characters",
	})
}
