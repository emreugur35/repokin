package index

import (
	"strings"
	"testing"
	"time"
)

// The code names a text of the interface by its key only.
func TestInterfaceText(t *testing.T) {
	ix := project(t, map[string]string{
		"src/locales/en.json":    "{\n  \"errors\": {\n    \"fileTooBig\": \"File is too big. Limit: {{max}}.\",\n    \"title\": \"Something is wrong\"\n  }\n}\n",
		"src/locales/tr.json":    "{\n  \"errors\": {\n    \"fileTooBig\": \"Dosya çok büyük. Sınır: {{max}}.\",\n    \"title\": \"Bir sorun var\"\n  }\n}\n",
		"src/upload.ts":          "export function check(size: number) {\n  if (size > 4) {\n    throw new Error(t(\"errors.fileTooBig\"))\n  }\n}\n",
		"lang/en/orders.php":     "<?php\nreturn [\n    'not_found' => 'No such order',\n];\n",
		"app/Order.php":          "<?php\nclass Order {\n    public function find() {\n        abort(404, __('orders.not_found'));\n    }\n}\n",
		"lang/de.json":           "{\n    \"Save the order\": \"Bestellung sichern\"\n}\n",
		"lang/en.json":           "{\n    \"Save the order\": \"Save the order\"\n}\n",
		"src/Form.vue":           "<template>\n  <button>{{ $t('Save the order') }}</button>\n</template>\n",
		"res/values/strings.xml": "<resources>\n    <string name=\"empty_cart\">Your cart is empty</string>\n</resources>\n",
		"app/Cart.kt":            "fun show() {\n    text(R.string.empty_cart)\n}\n",
		"src/other.ts":           "export const title = 1\n",
	})
	for ask, want := range map[string]string{
		"File is too big":    "has the key errors.fileTooBig (src/locales/en.json:3), used here:\nsrc/upload.ts\n  3 ",
		"Dosya çok büyük":    "has the key errors.fileTooBig (src/locales/tr.json:3), used here:\nsrc/upload.ts\n  3 ",
		"No such order":      "has the key orders.not_found (lang/en/orders.php:3), used here:\napp/Order.php\n  4 ",
		"Save the order":     "has the key Save the order (lang/en.json:2), used here:\nsrc/Form.vue\n  2 ",
		"Your cart is empty": "has the key empty_cart (res/values/strings.xml:2), used here:\napp/Cart.kt\n  2 ",
	} {
		if o := ix.find([]string{ask}, 0); !strings.Contains(o, want) {
			t.Errorf("%s: no %q in\n%s", ask, want, o)
		}
	}
	// "title" alone is no sign of this text, and a part of a text inside of another one neither.
	for _, ask := range []string{"Something is wrong", "is too big"} {
		if o := ix.find([]string{ask}, 0); strings.Contains(o, "has the key") {
			t.Errorf("%s: %s", ask, o)
		}
	}
}

func TestTranslation(t *testing.T) {
	for p, want := range map[string]bool{
		"lang/en/orders.php": true, "src/locales/pt-BR.json": true, "res/values/strings.xml": true, "res/values-de/strings.xml": true, "config/locales/en.yml": true, "App/de.lproj/Main.strings": true, "app/assets/i18n/strings_tr.i18n.json": true,
		"src/lang/parser.ts": false, "src/en/orders.ts": false, "app/messages/Chat.vue": false, "src/messages/index.ts": false, "res/values/colors.xml": false, "en.json": false,
	} {
		if translation(p) != want {
			t.Errorf("%s: %v", p, !want)
		}
	}
}

// A file can be broken, and letters can change their length in lower case.
func TestHostileTranslations(t *testing.T) {
	long := strings.Repeat("{\"a\": \"save the order\",\n", 4000)
	ix := project(t, map[string]string{
		"lang/en.json": long, "lang/tr.json": "{\n  \"İİİİİİİİ\": \"save the order\"\n}", "lang/de.json": "save the order", "lang/fr.yml": "save the order\n\": \"save the order", "a.ts": "export const a = t('İİİİİİİİ')\n",
	})
	at := time.Now()
	s := ix.find([]string{"Save the order", "İİİİ İİİİ"}, 0)
	if d := time.Since(at); d > 2*time.Second || len(s) > 20480 {
		t.Errorf("%v, %d bytes", d, len(s))
	}
}
