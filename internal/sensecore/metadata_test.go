package sensecore

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestConfigurationDigests(t *testing.T) {
	check := func(got string, err error, canonical string) {
		t.Helper()
		if err != nil || got != fmt.Sprintf("%x", sha256.Sum256([]byte(canonical))) {
			t.Errorf("unexpected digest %q for %q: %v", got, canonical, err)
		}
	}

	got, err := commandDigest([]string{"sh", "-c", "echo a && echo b\n"})
	check(got, err, `["sh","-c","echo a \u0026\u0026 echo b\n"]`)
	got, err = commandDigest(nil)
	check(got, err, "[]")

	for _, env := range [][]envVar{
		{{Key: "Z", Value: "值=1"}, {Key: "A"}, {Key: "Z", Value: " 2 "}},
		{{Name: "Z", Value: "值=1"}, {Name: "A"}, {Name: "Z", Value: " 2 "}},
	} {
		got, err = envDigest(env)
		check(got, err, "Z=值=1\nA=\nZ= 2 ")
	}
	got, err = envDigest(nil)
	check(got, err, "")
}
