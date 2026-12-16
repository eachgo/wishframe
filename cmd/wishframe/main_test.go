package main

import (
	"path/filepath"
	"testing"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		want    string
		wantErr bool
	}{
		{name: "no args opens a blank document", args: nil, want: ""},
		{name: "one path", args: []string{"testdata/sample.wishframe.json"}, want: "testdata/sample.wishframe.json"},
		{name: "path is cleaned", args: []string{"./docs/../a.wishframe.json"}, want: "a.wishframe.json"},
		{name: "flag is rejected", args: []string{"--help"}, wantErr: true},
		{name: "two args are rejected", args: []string{"a.json", "b.json"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseArgs(tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseArgs(%v) = %q, want an error", tc.args, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs(%v): %v", tc.args, err)
			}
			// Windows 上 Clean 会换成反斜杠，比较时跟随平台。
			want := tc.want
			if want != "" {
				want = filepath.Clean(want)
			}
			if got != want {
				t.Fatalf("parseArgs(%v) = %q, want %q", tc.args, got, want)
			}
		})
	}
}
