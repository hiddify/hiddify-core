package config

import (
	"encoding/json"
	"testing"
)

// NTP is on by default, so options written with it off must read back off.
func TestEnableNTPOffSurvivesARoundTrip(t *testing.T) {
	hopt := DefaultHiddifyOptions()
	hopt.EnableNTP = false
	content, err := json.Marshal(hopt)
	if err != nil {
		t.Fatal(err)
	}
	read := DefaultHiddifyOptions()
	if err := json.Unmarshal(content, read); err != nil {
		t.Fatal(err)
	}
	if read.EnableNTP {
		t.Fatal("enable-ntp: false was lost, NTP is on again")
	}
}
