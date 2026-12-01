package yamlx

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// randomDoc builds a mapping of top-level keys, some scalars and some lists,
// separated by random blank lines and comments.
func randomDoc(r *rand.Rand) (text string, keys []string) {
	var b strings.Builder
	if r.Intn(2) == 0 {
		b.WriteString("# header comment\n")
	}
	for i := 0; i < 2+r.Intn(6); i++ {
		key := fmt.Sprintf("key%d", i)
		keys = append(keys, key)
		for j := 0; j < r.Intn(3); j++ {
			if r.Intn(2) == 0 {
				b.WriteString("\n")
			} else {
				fmt.Fprintf(&b, "# note %d\n", r.Intn(100))
			}
		}
		if r.Intn(2) == 0 {
			fmt.Fprintf(&b, "%s: value-%d\n", key, i)
			continue
		}
		fmt.Fprintf(&b, "%s:\n", key)
		for j := 0; j < 1+r.Intn(3); j++ {
			fmt.Fprintf(&b, "  - item-%d\n", j)
			if r.Intn(4) == 0 {
				b.WriteString("  # inside the list\n")
			}
		}
	}
	return b.String(), keys
}

func lines(s string) []string { return strings.SplitAfter(s, "\n") }

// Editing one key may change only that key's block: every line before the block
// and every line after it stays as it was.
func TestEditingOneKeyNeverTouchesTheRest(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 300; n++ {
		src, keys := randomDoc(r)
		key := keys[r.Intn(len(keys))]
		d, err := Parse([]byte(src))
		if err != nil {
			t.Fatalf("doc %d does not parse: %v\n%s", n, err, src)
		}
		before := lines(src)
		start := d.Line(key) - 1
		end := len(before)
		if i := indexOf(keys, key); i+1 < len(keys) {
			end = d.Line(keys[i+1]) - 1
		}
		for end > start+1 && isBlankOrComment(before[end-1]) {
			end--
		}

		if err := d.Set(key, []string{"changed"}); err != nil {
			t.Fatalf("doc %d: %v", n, err)
		}
		after := lines(string(d.Bytes()))

		for i := 0; i < start; i++ {
			if after[i] != before[i] {
				t.Fatalf("doc %d: line %d before the block changed\n--- before\n%s--- after\n%s", n, i+1, src, d.Bytes())
			}
		}
		wantTail := strings.Join(before[end:], "")
		if !strings.HasSuffix(string(d.Bytes()), wantTail) {
			t.Fatalf("doc %d: what follows the block changed\n--- before\n%s--- after\n%s", n, src, d.Bytes())
		}
		var got []string
		if err := d.Decode(key, &got); err != nil || len(got) != 1 || got[0] != "changed" {
			t.Fatalf("doc %d: the new value was not written: %v %v", n, got, err)
		}
		for _, other := range keys {
			if other != key && !d.Has(other) {
				t.Fatalf("doc %d: key %s disappeared", n, other)
			}
		}
	}
}

func TestDeletingOneKeyNeverTouchesTheRest(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for n := 0; n < 300; n++ {
		src, keys := randomDoc(r)
		key := keys[r.Intn(len(keys))]
		d, _ := Parse([]byte(src))

		if err := d.Delete(key); err != nil {
			t.Fatalf("doc %d: %v", n, err)
		}

		if d.Has(key) {
			t.Fatalf("doc %d: %s still there\n%s", n, key, d.Bytes())
		}
		for _, other := range keys {
			if other != key && !d.Has(other) {
				t.Fatalf("doc %d: key %s disappeared\n%s", n, other, d.Bytes())
			}
		}
	}
}

func TestSettingTheSameValueTwiceIsStable(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for n := 0; n < 200; n++ {
		src, keys := randomDoc(r)
		d, _ := Parse([]byte(src))
		key := keys[r.Intn(len(keys))]

		_ = d.Set(key, []string{"a", "b"})
		once := string(d.Bytes())
		_ = d.Set(key, []string{"a", "b"})

		if string(d.Bytes()) != once {
			t.Fatalf("doc %d: a second Set changed the text", n)
		}
	}
}

func indexOf(list []string, want string) int {
	for i, v := range list {
		if v == want {
			return i
		}
	}
	return -1
}
