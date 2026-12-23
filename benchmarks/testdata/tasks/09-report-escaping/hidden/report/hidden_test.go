package report

import "testing"

func TestHidden(t *testing.T) {
	got := CSV([][]string{{"a", "b,c"}, {`say "hi"`, "x\ny"}, {"=1+1", "-2"}, {"@a,b", ""}})
	want := "a,\"b,c\"\n\"say \"\"hi\"\"\",\"x\ny\"\n'=1+1,'-2\n\"'@a,b\",\n"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
