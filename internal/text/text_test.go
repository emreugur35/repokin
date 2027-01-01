package text

import (
	"maps"
	"reflect"
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	for in, want := range map[string][]string{
		"routeUsageState":       {"route", "usage", "state"},
		"HTTPServer policies":   {"http", "server", "policy"},
		"FREE_ROUTE_LIMITS":     {"free", "route", "limit"},
		"Çerez bildirimi":       {"cerez", "bildirimi"},
		"resources/js/Lib/a.ts": {"resource", "js", "lib", "ts"},
	} {
		if got := Split(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestMask(t *testing.T) {
	for _, s := range []string{"password: hunter2hunter2", "API_KEY=abcdef123456", "'token' => 'abcdef123456'", "https://bob:s3cretpw@host/x", "key ghp_abcdefghijklmnopqrstuvwxyz012345", "| **Şifre:** gizli12345 |"} {
		if m := Mask(s); !strings.Contains(m, "[masked]") || strings.Contains(m, "hunter2") || strings.Contains(m, "abcdef123456") || strings.Contains(m, "s3cretpw") || strings.Contains(m, "gizli12345") {
			t.Errorf("%q became %q", s, m)
		}
	}
	for _, s := range []string{"app/Http/Controllers/Auth/PasswordResetController.php  reset 10-20", "resources/js/token.ts  readToken 4-9"} {
		if Mask(s) != s {
			t.Errorf("%q changed to %q", s, Mask(s))
		}
	}
}

func TestMaskCode(t *testing.T) {
	for _, s := range []string{
		"$token = $request->input('token');", "const token = getToken();", "'password' => 'required|min:8',", "token: string;",
		"$secret = config('services.x.secret');", "'password' => 'hashed',", "if ($token === null) {", "function f(password: string) {}",
		"cfg.Token = settings.TokenValue", "token, err := parseToken(input)", "const tokenField = \"token\";", "const label = t('password');", "<input type=\"password\" name=\"password\">",
		"$status = Password::reset($data, function () {", "protected $hidden = ['smtp_password', 'pop_password'];", "'table' => env('RESET_TOKEN_TABLE', 'password_reset_tokens'),",
		"[Token(\"access\")] string token", "if token == \"\" {", "const { token } = props;", "'secret' => env('STRIPE_SECRET'),", "$user->password = Hash::make($password);",
	} {
		if m := MaskCode(s); m != s {
			t.Errorf("%q became %q", s, m)
		}
	}
	for _, s := range []string{
		"'password' => 'hunter2hunter2',", "const apiKey = \"abcdef123456\";", "env('API_KEY', 'abcdef123456')", "// password: abcdef123456",
		"define('DB_PASSWORD', 'hunter2hunter2');", "$dsn = 'mysql://bob:s3cretpw@host/x';", "$k = 'ghp_abcdefghijklmnopqrstuvwxyz012345';",
		"'token' => env('X_TOKEN', 'abcdef123456'),", "password := \"hunter2hunter2\"", "var apiKey string = \"hunter2hunter2\"", "const apiKey: string = \"abcdef123456\";",
		"password: str = \"hunter2hunter2\"", "define('AUTH_KEY', 'hunter2hunter2');", "headers = {\"Authorization\": \"Bearer hunter2hunter2\"}", "curl -u bob:hunter2hunter2 https://example.com",
		"private static final String DB_PASSWORD = \"hunter2hunter2\";", "let secret_token = \"hunter2hunter2\";",
		"const JWT_SECRET = process.env.JWT_SECRET || 'hunter2hunter2';", "const password = config.password ?? 'hunter2hunter2';", "SECRET = os.environ.get(\"SECRET\") or \"hunter2hunter2\"",
		"const o = { secretValue: \"hunter2t5\", region: region || \"eu-west-1\" };", "credentials = \"hunter2hunter2\" or \"fallback\"", "passwordProd = \"hunter2-prod-9931\"  # or \"backup1\"",
		"apiKeyLive: \"hunter2hunter2\" ?? \"fallback\"", "connect(userPassword1, \"hunter2-prod-9931\", host || \"localhost\")", "private_key_id = \"hunter2x9\" if prod or \"none12\"",
		"var sessionSecret = []byte(\"hunter2hunter2\")", "password = b\"hunter2hunter2\"", "string password = @\"hunter2hunter2\";",
	} {
		if m := MaskCode(s); !strings.Contains(m, "[masked]") || strings.Contains(m, "hunter2") || strings.Contains(m, "abcdef123456") || strings.Contains(m, "s3cretpw") || strings.Contains(m, "ghp_") {
			t.Errorf("%q became %q", s, m)
		}
	}
}

func TestMoreSecrets(t *testing.T) {
	for _, s := range []string{
		"aws_secret_access_key = \"abcdefghij0123456789abcdefghij0123456789\"", "xoxb-123456789012-abcdefghij", "'private_key' => 'abcdefghij0123456789',",
		"https://hooks.slack.com/services/T00000000/B00000000/abcdefghij0123456789", "APP_KEY: 'base64:abcdefghij0123456789abcdefghij='", "const dbPass = \"\"; $db_pass = 'abcdefghij0123';",
		"SG.abcdefghij0123456789.abcdefghij0123456789", "-----BEGIN RSA PRIVATE KEY-----\nabcdefghij0123\n-----END RSA PRIVATE KEY-----",
	} {
		for _, m := range []string{Mask(s), MaskCode(s)} {
			if strings.Contains(m, "abcdefghij") {
				t.Errorf("%q became %q", s, m)
			}
		}
	}
	for _, s := range []string{"$this->authKey = $key;", "foreach ($rows as $accessKey => $row) {", "private key: string;", "const tokenType = opts.type || 'bearer';", "const isToken = kind === 'token' || kind === 'secret_kind';", "type AccessKey struct {", "signingKey := loadKey(path)", "only `:api_key`, `:oauth_token` or `:session_token`)"} {
		if m := MaskCode(s); m != s {
			t.Errorf("%q became %q", s, m)
		}
	}
}

func TestVisible(t *testing.T) {
	tag := string([]rune{0xe0049, 0xe0047, 0x202e, 0x200b, 0x2066, 0xe0157, 0xfe03})
	if got := Mask("a" + tag + "b\x1b[31m\tç\n"); got != "ab[31m\tç\n" {
		t.Errorf("%q", got)
	}
	for _, s := range []string{"plain\ttext\n", "görünür – metin 日本", "👨‍👩‍👧 family", "⚠️ care"} { // joiners are part of emoji
		if Visible(s) != s {
			t.Errorf("%q became %q", s, Visible(s))
		}
	}
}

// The counter remembers spellings, which must not change what is counted.
func TestCounterAgreesWithEachWord(t *testing.T) {
	c := NewCounter(12)
	for _, s := range []string{
		"orderTotal OrderTotals ORDER_TOTAL order", "HTTPServer parseURLs x y2 2FA ids Policies", "siparişDurumu İptalEt ABé aéB ŞIK", "a\xffbc \xc3 naïveBayes 日本語Text", "averyveryverylongword short", "",
	} {
		want := map[string]int{}
		EachWord(s, func(w string) {
			if len(w) <= 12 {
				want[w]++
			}
		})
		for range 2 { // the second time every spelling is known
			if got := c.Count(s); !maps.Equal(got, want) {
				t.Errorf("%q: got %v, want %v", s, got, want)
			}
		}
	}
}
