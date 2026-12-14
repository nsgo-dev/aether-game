package auth

// ErrorCodes lists every ErrorResponse.Code the account API can answer with. Clients localize each one ("reason.auth.<code>"); TestEveryErrorCodeIsListed keeps the list in step with the handlers.
var ErrorCodes = []string{
	"account_banned",
	"account_exists",
	"account_locked",
	"accounts_disabled",
	"confirm_mismatch",
	"internal",
	"invalid_account",
	"invalid_class",
	"invalid_credentials",
	"invalid_json",
	"invalid_name",
	"invalid_password",
	"method_not_allowed",
	"name_length",
	"name_profanity",
	"name_reserved",
	"name_script",
	"name_taken",
	"not_found",
	"online",
	"rate_limited",
	"register_limited",
	"roster_full",
	"same_password",
	"unauthorized",
	"unsupported",
}

// ValidationError.Detail values: the specific rule an input broke, so clients can show a localized inline message next to the field.
const (
	DetailAccountLength  = "account-length"
	DetailAccountCharset = "account-charset"
	DetailPasswordLength = "password-length"
	DetailNameEmpty      = "name-empty"
	DetailNameTooLong    = "name-too-long"
	DetailNameCharset    = "name-charset"
)

// ValidationDetails lists every ValidationError.Detail value.
var ValidationDetails = []string{
	DetailAccountLength,
	DetailAccountCharset,
	DetailPasswordLength,
	DetailNameEmpty,
	DetailNameTooLong,
	DetailNameCharset,
}
