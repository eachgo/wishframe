package main

import (
	"path/filepath"
	"testing"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantPath string
		wantNoBr bool
		wantHelp bool
		wantErr  bool
	}{
		{name: "no args opens a blank document", args: nil},
		{name: "one path", args: []string{"testdata/sample.wishframe.json"},
			wantPath: "testdata/sample.wishframe.json"},
		{name: "path is cleaned", args: []string{"./docs/../a.wishframe.json"}, wantPath: "a.wishframe.json"},
		{name: "no-bridge flag alone", args: []string{"--no-bridge"}, wantNoBr: true},
		{name: "no-bridge before path", args: []string{"--no-bridge", "a.wishframe.json"},
			wantNoBr: true, wantPath: "a.wishframe.json"},
		{name: "no-bridge after path", args: []string{"a.wishframe.json", "--no-bridge"},
			wantNoBr: true, wantPath: "a.wishframe.json"},
		{name: "help", args: []string{"--help"}, wantHelp: true},
		{name: "flag is rejected", args: []string{"--nope"}, wantErr: true},
		{name: "two paths are rejected", args: []string{"a.json", "b.json"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseArgs(tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseArgs(%v) = %+v, want an error", tc.args, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs(%v): %v", tc.args, err)
			}
			// Windows 上 Clean 会换成反斜杠，比较时跟随平台。
			wantPath := tc.wantPath
			if wantPath != "" {
				wantPath = filepath.Clean(wantPath)
			}
			if got.path != wantPath {
				t.Fatalf("path = %q, want %q", got.path, wantPath)
			}
			if got.noBridge != tc.wantNoBr {
				t.Fatalf("noBridge = %v, want %v", got.noBridge, tc.wantNoBr)
			}
			if got.help != tc.wantHelp {
				t.Fatalf("help = %v, want %v", got.help, tc.wantHelp)
			}
		})
	}
}
