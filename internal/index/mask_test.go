package index

import (
	"strings"
	"testing"
)

// A credential is found although its name stands on the line before, in the names of
// files and symbols and where a long comment is cut. A bundle in one line stays fast.
func TestMaskedLines(t *testing.T) {
	id := "AKIA" + "Z7Q2M9X4B1C8D5F3"
	ix := project(t, map[string]string{
		"src/shop.py":            "def connect_shop():\n    password = (\n        \"hunter2hunter2\"\n    )\n    return open_shop(password)\n",
		"src/" + id + ".go":      "package shop\n\nfunc " + id + "() {\n\tconnect_shop()\n\tconnect_shop()\n}\n",
		"src/" + id + "_test.go": "package shop\n\nfunc TestShop() {\n\tconnect_shop()\n}\n",
		"docs/basket.md":         "# postgres://shop:hunter2hunter2@db.example.com:5432/shop_of_production opens the shop password\n\nThe password of the shop.\n",
		"docs/shop.md":           "# Shop\n\n```yaml\nshop:\n  password:\n    hunter2hunter2\n  DEPLOY_SIGNING_KEY: hunter2hunter2\n```\n",
		"src/bundle.js":          "var connectShop=function(){" + strings.Repeat("token.key=secret(value);", 16_000) + "}\n",
	})
	s := find(t, ix, "connect_shop", "password") + find(t, ix, "deploy signing key")
	wants(t, s, "return open_shop(password)", "3         \"[masked]\"", "DEPLOY_SIGNING_KEY: [masked]", "src/[masked].go\n", "postgres://shop:[masked]@")
	if strings.Contains(s, "hunter2") || strings.Contains(s, id) {
		t.Errorf("%s", s)
	}
}
