package tools_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// fakeIptables stores rules in $RULES, one per line without the rule number.
// Like iptables, it rejects a rule number given with -C.
const fakeIptables = `#!/bin/bash
table=filter
if [[ "$1" == -t ]]; then table=$2; shift 2; fi
op=$1 chain=$2; shift 2
if [[ "$1" =~ ^[0-9]+$ ]]; then
    [[ "$op" == -I ]] || { echo "Bad argument '$1'" >&2; exit 2; }
    shift
fi
rule="$table $chain $*"
case "$op" in
    -C) grep -qxF -- "$rule" "$RULES" ;;
    -I|-A) echo "$rule" >> "$RULES" ;;
    *) exit 2 ;;
esac
`

func TestIptablesEnsureIsIdempotent(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"insert":             {[]string{"-I", "INPUT", "-j", "JT"}, "filter INPUT -j JT\n"},
		"insert at number":   {[]string{"-I", "INPUT", "2", "-j", "JT"}, "filter INPUT -j JT\n"},
		"table and number":   {[]string{"-t", "nat", "-I", "PREROUTING", "10", "-j", "JT"}, "nat PREROUTING -j JT\n"},
		"append":             {[]string{"-A", "INPUT", "-j", "JT"}, "filter INPUT -j JT\n"},
		"other numbers kept": {[]string{"-I", "INPUT", "2", "-p", "tcp", "--dport", "443", "-j", "JT"}, "filter INPUT -p tcp --dport 443 -j JT\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			rules := filepath.Join(dir, "rules")
			if err := os.WriteFile(filepath.Join(dir, "iptables"), []byte(fakeIptables), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(rules, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				cmd := exec.Command("bash", append([]string{"iptables-ensure.sh"}, tc.args...)...)
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "RULES="+rules)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("run %d: %v\n%s", i+1, err, out)
				}
			}
			got, err := os.ReadFile(rules)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("rules after two runs:\n%swant:\n%s", got, tc.want)
			}
		})
	}
}
