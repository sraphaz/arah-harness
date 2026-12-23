package harness

import "testing"

func TestTestCommandUsesCmdForWindowsChainWithoutPwsh(t *testing.T) {
	got := testCommand("npm test && dotnet test", "windows", "")
	want := []string{"cmd.exe", "/D", "/S", "/C", "npm test && dotnet test"}
	if len(got) != len(want) {
		t.Fatalf("len=%d want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg %d = %q want %q (%v)", i, got[i], want[i], got)
		}
	}
}
