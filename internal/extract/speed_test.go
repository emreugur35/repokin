package extract

import (
	"strings"
	"testing"
	"time"
)

// A file at the size limit must stay cheap even when it is broken on purpose.
func TestLargeBrokenFiles(t *testing.T) {
	if raceOn {
		t.Skip("the race detector makes timing meaningless")
	}
	const size = 390_000
	for name, unit := range map[string]string{
		"open functions": "function a() {\n", "open quotes": "'a\n", "heredocs": "$a = <<<X\n", "templates": "`${", "comments": "/* a\n",
		"calls": "Route::get('/a', [A::class, 'b'])\n", "groups": "Route::prefix('a')->group(function () {\n", "braces": "{a,b}/", "regex": "=/a[\n", "imports": "import a\n", "words": "a.b/c ",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "<?php\n" + strings.Repeat(unit, size/len(unit))
			for _, p := range []string{"routes/a.php", "a.tsx", "a.blade.php", "a.md", "a.go"} {
				t0 := time.Now()
				Parse(p, src)
				if d := time.Since(t0); d > 2*time.Second {
					t.Errorf("%s took %v", p, d.Round(time.Millisecond))
				}
			}
		})
	}
}
