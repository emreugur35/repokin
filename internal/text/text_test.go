package text

import (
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
		"const { token } = props;", "'secret' => env('STRIPE_SECRET'),", "$user->password = Hash::make($password);",
	} {
		if m := MaskCode(s); m != s {
			t.Errorf("%q became %q", s, m)
		}
	}
	for _, s := range []string{
		"'password' => 'hunter2hunter2',", "const apiKey = \"abcdef123456\";", "env('API_KEY', 'abcdef123456')", "// password: abcdef123456",
		"define('DB_PASSWORD', 'hunter2hunter2');", "$dsn = 'mysql://bob:s3cretpw@host/x';", "$k = 'ghp_abcdefghijklmnopqrstuvwxyz012345';",
		"'token' => env('X_TOKEN', 'abcdef123456'),",
	} {
		if m := MaskCode(s); !strings.Contains(m, "[masked]") || strings.Contains(m, "hunter2") || strings.Contains(m, "abcdef123456") || strings.Contains(m, "s3cretpw") || strings.Contains(m, "ghp_") {
			t.Errorf("%q became %q", s, m)
		}
	}
}
