package k0supgrade

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

func TestVersionsCompareByMajorMinorPatchThenNumericBuild(t *testing.T) {
	cases := []struct {
		lower, higher string
	}{
		{"v1.33.9+k0s.9", "v1.34.0+k0s.0"},
		{"v1.34.2+k0s.5", "v1.34.3+k0s.0"},
		{"v2.0.0+k0s.0", "v10.0.0+k0s.0"},
		{"v1.34.3+k0s.2", "v1.34.3+k0s.10"},
	}

	for _, c := range cases {
		lower, higher := mustParse(t, c.lower), mustParse(t, c.higher)
		if lower.compare(higher) >= 0 || higher.compare(lower) <= 0 {
			t.Errorf("compare(%s, %s) = %d and reverse = %d, want negative and positive", c.lower, c.higher, lower.compare(higher), higher.compare(lower))
		}
	}
}

func TestEqualVersionsCompareAsZero(t *testing.T) {
	if got := mustParse(t, "v1.34.3+k0s.1").compare(mustParse(t, "v1.34.3+k0s.1")); got != 0 {
		t.Errorf("compare = %d, want 0", got)
	}
}

func TestAKubeletVersionWithoutABuildNumberParsesWithBuildZero(t *testing.T) {
	got := mustParse(t, "v1.34.3+k0s")

	if got != (version{1, 34, 3, 0}) {
		t.Errorf("parsed %+v, want 1.34.3 build 0", got)
	}
}

func TestSomethingThatIsNotAK0sVersionIsRejected(t *testing.T) {
	for _, bad := range []string{"", "1.34.3", "v1.34", "v1.34.3-rc1", "v1.34.3+k0s.x"} {
		if _, err := parseVersion(bad); err == nil {
			t.Errorf("parseVersion(%q) succeeded, want an error", bad)
		}
	}
}

func TestTheLowestVersionIsFoundInAnyOrder(t *testing.T) {
	versions := []version{mustParse(t, "v1.34.3+k0s.0"), mustParse(t, "v1.33.9+k0s.1"), mustParse(t, "v1.34.0+k0s.0")}

	low, found := lowest(versions)

	if !found || low.String() != "v1.33.9+k0s.1" {
		t.Errorf("lowest = %s, found = %v, want v1.33.9+k0s.1", low, found)
	}
}

func TestNoVersionsHaveNoLowest(t *testing.T) {
	if _, found := lowest(nil); found {
		t.Error("lowest(nil) found a version, want none")
	}
}

func mustParse(t *testing.T, s string) version {
	t.Helper()
	v, err := parseVersion(s)
	if err != nil {
		t.Fatal(err)
	}

	return v
}

func TestEveryVersionTheCRDAcceptsParses(t *testing.T) {
	raw, err := os.ReadFile("../../api/v1alpha1/schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var crd struct {
		Pattern string `json:"pattern"`
	}
	if err := json.Unmarshal(extractVersionField(t, raw), &crd); err != nil {
		t.Fatal(err)
	}
	rule := regexp.MustCompile(crd.Pattern)

	for _, s := range []string{"v1.34.3+k0s.12", "v1.30.2+k0s.0", "v0.0.1+k0s.7", "v10.20.30+k0s.100"} {
		if !rule.MatchString(s) {
			t.Fatalf("the CRD pattern refuses %q", s)
		}
		mustParse(t, s)
	}
}

func extractVersionField(t *testing.T, raw []byte) []byte {
	t.Helper()
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	found := findKey(doc, "version")
	out, err := json.Marshal(found)
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func findKey(node any, key string) any {
	switch n := node.(type) {
	case map[string]any:
		if v, ok := n[key].(map[string]any); ok {
			if _, has := v["pattern"]; has {
				return v
			}
		}
		for _, child := range n {
			if r := findKey(child, key); r != nil {
				return r
			}
		}
	case []any:
		for _, child := range n {
			if r := findKey(child, key); r != nil {
				return r
			}
		}
	}

	return nil
}
