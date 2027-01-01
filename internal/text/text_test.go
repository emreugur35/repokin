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

func TestMaskConf(t *testing.T) {
	for _, s := range []string{
		"<password>hunterhunter</password>", `<add key="ApiKey" value="hunter2hunter2" />`, `<string name="maps_key">hunter2hunter2</string>`, "STRIPE_KEY=hunter2hunter2", "  cookie_secret: hunter2hunter2",
		"DB_PASS=s3same7", "password: hunter", "ENV DB_PASSWORD hunter22", "CREATE USER shop IDENTIFIED BY 'hunter';", "CREATE LOGIN shop WITH PASSWORD = N'hunterhunter'", `<shop.pass>hunter22</shop.pass>`, `<shop.token><![CDATA[hunter22]]>`,
		`<string name="maps_key" translatable="false">hunter2hunter2</string>`, `{ "name": "DB_PASSWORD", "value": "hunterhunter" }`, `<key>ShopApiKey</key><string>hunter2hunter2</string>`, "run: sqlcmd -U sa -P 'hunter2hunter2'",
		"DB_PASSWORD=hunterhunter", "export MAIL_TOKEN='hunter2hunter2'", `"apiKey": "hunter2hunter2",`, "spring.datasource.password=hunterhunter", "- REDIS_PASSWORD=hunterhunter",
	} {
		if m := MaskConf(s); strings.Contains(m, "hunter") || !strings.Contains(m, "[masked]") {
			t.Errorf("%q became %q", s, m)
		}
	}
	for _, s := range []string{
		"  GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}", "key: ${{ runner.os }}-node-${{ hashFiles('x') }}", "cache-key: node-modules", "secrets: inherit", "id-token: write", `"private": "packages/app1"`, "APP_KEY=", "access: public",
		"GITHUB_TOKEN: ${{secrets.GITHUB_TOKEN}}", `"js-tokens": "^4.0.0"`, `"passport-local": "^1.0.0-beta.2"`, "ACCESS_TOKEN_TTL=864000000", "DB_PASSWORD_FILE=/run/secrets/db2_password", "PASSENGER_VERSION=6.0.20-rc1", "password: string", "password text NOT NULL",
	} {
		if m := MaskConf(s); m != s {
			t.Errorf("%q became %q", s, m)
		}
	}
}

// In a file of settings the name and the value can stand on different lines.
func TestMaskLine(t *testing.T) {
	for src, want := range map[string]string{
		"- name: DB_PASSWORD\n  value: hunter22":                                "  value: [masked]",
		"- value: \"hunter22\"\n  name: DB_PASSWORD":                            "  name: DB_PASSWORD",
		"<key>ShopToken</key>\n<string>hunter22</string>":                       "<string>[masked]</string>",
		"<key>ShopVersion</key>\n<string>1.4.22</string>":                       "<string>1.4.22</string>",
		"<name>shop.password</name>\n<value>hunterhunter</value>":               "<value>[masked]</value>",
		"password: |\n  hunter22":                                               "  [masked]",
		"api_keys:\n  - first\n  - hunter22":                                    "  - [masked]",
		"api_keys:\n- hunter22":                                                 "- [masked]",
		"secret = \"\"\"\nhunter22":                                             "[masked]",
		"shop.password=\\\n  hunter22":                                          "  [masked]",
		"\"Jwt\": {\n  \"Issuer\": \"shop\",\n  \"Key\": \"hunter22hunter\"":    "  \"Key\": \"[masked]\"",
		"variable \"db_password\" {\n  type = string\n  default = \"hunter22\"": "  default = \"[masked]\"",
		"a: 1\ntokens: [\"hunter22\", \"hunter33\"]":                            "tokens: [\"[masked]\", \"[masked]\"]",
		// What stands below an empty secret has a name of its own.
		"S3_SECRET_KEY=\nS3_TIMEOUT=60000000":           "S3_TIMEOUT=60000000",
		"github-token:\n  description: \"Token 2\"":     "  description: \"Token 2\"",
		"secrets:\n  - db_password2":                    "  - db_password2",
		"env:\n  - name: SHOP_URL\n    value: shop2345": "    value: shop2345",
	} {
		lines := strings.Split(src, "\n")
		if i := len(lines) - 1; MaskLine(lines[i], lines, i) != want {
			t.Errorf("%q became %q", src, MaskLine(lines[i], lines, i))
		}
	}
	if lines := []string{"- value: hunter22", "  name: DB_PASSWORD"}; MaskLine(lines[0], lines, 0) != "- value: [masked]" {
		t.Errorf("the name below is not seen: %q", MaskLine(lines[0], lines, 0))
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

const (
	hexes = "9f86d081884c7d659a2feaa0c55ad0159f86d081884c7d659a2feaa0c55ad015"
	lots  = "aB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY3zA5bC7dE8fG"
)

// The prefixes stand apart from the values, or a scanner would report this file.
func TestTokensOfIssuers(t *testing.T) {
	for prefix, rest := range map[string]string{
		"ghs_": "123456_eyJ" + lots + "." + lots + "." + lots, "glrt-": lots[:20], "gldt-": lots[:20], "glptt-": hexes[:40], "shpat_": hexes[:32], "doo_v1_": hexes, "dapi": hexes[:32],
		"sbp_": hexes[:40], "rubygems_": hexes[:48], "cfut_": lots, "AQ.": "Ab8" + lots, "GOCSPX-": lots[:28], "hvs.": lots, "sntryu_": hexes, "pul-": hexes[:40], "lsv2_pt_": hexes[:32] + "_0a1b2c3d4e",
		"xoxe-1-": lots, "SK": hexes[:32], "123456789:AA": lots[:33], "whsec_": lots[:32], "ntn_": lots, "https://discord.com/api/webhooks/123456789012345678/": lots,
		"$2y$10$": lots, "": lots, // from an unknown issuer
	} {
		for _, s := range []string{"see " + prefix + rest + " for it", "x = \"" + prefix + rest + "\""} {
			for _, m := range []string{Mask(s), MaskCode(s)} {
				if !strings.Contains(m, "[masked]") || strings.Contains(m, rest[len(rest)-8:]) {
					t.Errorf("%s: %q", prefix, m)
				}
			}
		}
	}
}

func TestSecretsInManyForms(t *testing.T) {
	both := []string{
		"AWS_SECRET_ACCESS_KEY=abcdefghij0123456789", "SECRET_KEY=hunter2hunter22", "ENCRYPTION_KEY=0xhunter2hunter22", "SMTP_PASS=hunter2hunter22", "PASS=hunter2hunter22", "APP_KEY=base64:hunter2hunter22",
		"DB_PASSWORD=\"correct horse hunter2\"", "'secret' => 'keyboard hunter cat',", "redis://:hunter2hunter2@cache:6379/0", "postgres://shop:ab@hunter2@db/shop", "AccountName=shop;AccountKey=hunter2hunter22==;",
		"curl -u bob:hunter2hunter2 https://x", "curl --user 'bob:hunter2hunter2' https://x", "  -u bob:hunter2hunter2 \\", "--password hunter2hunter2", "docker login -u bob -p hunter2hunter2 registry.example.com", "tool deploy --token hunter2hunter2", "mysql -u root -phunter2hunter2 shop",
		"curl -H 'Authorization: token hunter2hunter2'", "if password == \"hunter2hunter2\" {", "if (token !== \"hunter2hunter2\") return", "CREATE USER bob IDENTIFIED BY 'hunter2hunter2';", "ALTER ROLE bob PASSWORD 'hunter2hunter2';",
		"storePassword \"hunter2hunter2\"", "#define WIFI_PASSWORD \"hunter2hunter2\"", "let password = String::from(\"hunter2hunter2\");", "const k = process.env.API_KEY || \"hunter2hunter2\"", "const API_KEY: &'static str = \"hunter2hunter2\";",
		"{\\\"password\\\":\\\"hunter2hunter2\\\"}", "var password = $\"hunter2hunter2\";", "<password>hunter2hunter2</password>", "{ user: \"bob\", pass: \"hunter2hunter2\" }", "define('DB_PASSWORD', 'hunter2hunter2');",
		"password: ${DB_PASSWORD:-hunter2hunter2}", "Driver={x};PWD=hunter2hunter2;", "password:\n  hunter2hunter2", "const token =\n  \"hunter2hunter2\"", "login(\"bob\", \"xK7kQ2mZ9pL4vhunter\")",
	}
	docs := []string{"DB_PASSWORD=ab,hunter2hunter2", "password: ab;hunter2", "Passwort: hunter2hunter2", "The password is `hunter2hunter2`."}
	for i, s := range append(both, docs...) {
		got := []string{Mask(s)}
		if i < len(both) {
			got = append(got, MaskCode(s))
		}
		for _, m := range got {
			if !strings.Contains(m, "[masked]") || strings.Contains(m, "hunter") || strings.Contains(m, "abcdefghij") {
				t.Errorf("%q became %q", s, m)
			}
		}
	}
}

// Hidden code makes an agent open the file again.
func TestHarmlessText(t *testing.T) {
	both := []string{
		"clientSecret: process.env.AUTH_GITHUB_SECRET,", "token: \"https://api.example.com/oauth2/token\",", "token: `${issuer}/oauth/access_token`,", "\"/invites?token=#{invitation.raw_token}\"", "password: z.string(),",
		"idToken: string | null;", "let accessToken: String", "ACCESS_TOKEN=$(curl -fsS \\", "echo \"API_TOKEN=$ACCESS_TOKEN\"", "password: System.get_env(\"AUTH_PASSWORD\")", "\"token\": \"<hex-access-token>\",", "--header \"X-Api-Key: your-api-key\"",
		"<label for=\"password\">Password:</label>", "@keyframes sk-chase-dot-before {", "DATABASE_URL=postgres://user:password@host:5432/db", "CSRFToken string `json:\"csrf_token\"`", "'password' => 'password',", "const key = \"users\"",
		"return hash(newPassword)", "https://example.com/js/app.js", "func IsPbkdf2Sha256Hash(hash []byte) bool {", "commit 496a9db2fba7e5a5b5e7b0a4b1b7ad7a5a1a9f10", "secret: '%env(WEBHOOK_SECRET)%'", "docker run --name mysql -p 3306:3306",
		"ssh-add --key ~/.ssh/id_ed25519", "src/Tests/Base64UrlSafe2Test.php", "integrity=\"sha384-dulfW0vmzZ638jigSgZXvDxMmd70GCnIv6oa+riKq6Kk4E0MKf7qmBfwP02wltv5\"", "if ($kind === 'password' || $kind === 'oauth2') {",
	}
	lines := []string{
		"token = %Token{scopes: [\"api\"]}", "password: @password,", "secret: ^secret}", "password: .init(parts[1]))", "$headers[] = 'JOB-TOKEN: '.$jobToken;", "fields = (\"password1\", \"password2\")", "l.token = Token{Line: l.line}",
		"def auth(self, password=None):", "query GetSession($sessionToken: String!) {", "if (token.lexeme != 'BlocBuilder') return null;", "let api_token = <String>::sse_decode(&mut deserializer);",
	}
	for i, s := range append(both, lines...) {
		if m := MaskCode(s); m != s {
			t.Errorf("code %q became %q", s, m)
		}
		if m := Mask(s); i < len(both) && m != s {
			t.Errorf("document %q became %q", s, m)
		}
	}
}
