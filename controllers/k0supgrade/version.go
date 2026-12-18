package k0supgrade

import (
	"fmt"
	"regexp"
	"strconv"
)

var versionPattern = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(?:\+k0s(?:\.(\d+))?)?$`)

type version struct {
	major, minor, patch, build int
}

func parseVersion(s string) (version, error) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return version{}, fmt.Errorf("%q is not a k0s version", s)
	}

	var parts [4]int
	for i := range parts {
		if m[i+1] == "" {
			continue
		}
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, fmt.Errorf("%q is not a k0s version: %w", s, err)
		}
		parts[i] = n
	}

	return version{parts[0], parts[1], parts[2], parts[3]}, nil
}

func (v version) compare(o version) int {
	for _, pair := range [][2]int{{v.major, o.major}, {v.minor, o.minor}, {v.patch, o.patch}, {v.build, o.build}} {
		if pair[0] != pair[1] {
			if pair[0] < pair[1] {
				return -1
			}

			return 1
		}
	}

	return 0
}

func (v version) String() string {
	return fmt.Sprintf("v%d.%d.%d+k0s.%d", v.major, v.minor, v.patch, v.build)
}

func (v version) minorLine() [2]int { return [2]int{v.major, v.minor} }

func lowest(versions []version) (version, bool) {
	if len(versions) == 0 {
		return version{}, false
	}

	low := versions[0]
	for _, v := range versions[1:] {
		if v.compare(low) < 0 {
			low = v
		}
	}

	return low, true
}
