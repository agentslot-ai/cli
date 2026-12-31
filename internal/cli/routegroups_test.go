package cli

import "testing"

func TestParseRouteGroupFlags(t *testing.T) {
	body, err := parseRouteGroupFlags([]string{"--name", "team", "--routing", "weight", "--stays", "session",
		"--member", "ins_a:300", "--member", "ins_b"})
	if err != nil {
		t.Fatal(err)
	}
	members, _ := body["members"].([]map[string]any)
	if body["name"] != "team" || body["routing"] != "weight" || body["stays"] != "session" || body["strategy"] != nil ||
		len(members) != 2 || members[0]["weight"] != 300 || members[1]["weight"] != nil {
		t.Fatalf("body = %+v", body)
	}
	// Nothing named leaves the routing to the server's default (Magpie's smart and auto).
	body, err = parseRouteGroupFlags([]string{"--name", "team"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := body["routing"]; ok || body["stays"] != nil || body["strategy"] != nil {
		t.Fatalf("defaults body = %+v", body)
	}
	if body, _ = parseRouteGroupFlags([]string{"--name", "team", "--strategy", "priority"}); body["strategy"] != "priority" {
		t.Fatalf("legacy strategy body = %+v", body)
	}
}
