package scan

import "testing"

func TestWanted(t *testing.T) {
	for _, p := range []string{".env", ".env.production", "a/.env.local", "config/prod.env", "wp-config.php", "wp-config-old.php", "credentials.json", "secrets.php",
		"service-account-x.json", "deploy.key", "db/dump.sql", ".aws/config.py", ".npmrc", "vendor/a/b.php", "node_modules/x/i.js", "public/build/a.js", "a.min.js", "logo.png"} {
		if Wanted(p) {
			t.Errorf("%s must not be read", p)
		}
	}
	for _, p := range []string{"app/Services/SecretService.php", "config/auth.php", "resources/js/env.ts", "docs/README.md", "main.go"} {
		if !Wanted(p) {
			t.Errorf("%s should be read", p)
		}
	}
}
