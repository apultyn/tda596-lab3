package tests

import (
	"crypto/sha1"
	"io"
	"strings"
	"testing"

	"tda596-lab3/src/chord"
)

func hashedID(address string) string {
	sum := sha1.Sum([]byte(address))
	return string(sum[:])
}

func TestParseConfigSeparateEndpoints(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		bindAddress string
		bindPort    string
		joinAddress string
		joinPort    string
		id          string
	}{
		{
			name:        "new ring",
			args:        []string{"-a", "127.0.0.1", "-p", "4170"},
			bindAddress: "127.0.0.1", bindPort: "4170", id: hashedID("127.0.0.1:4170"),
		},
		{
			name:        "join on same IP with different port",
			args:        []string{"-a", "127.0.0.1", "-p", "4171", "--ja", "127.0.0.1", "--jp", "4170"},
			bindAddress: "127.0.0.1", bindPort: "4171",
			joinAddress: "127.0.0.1", joinPort: "4170", id: hashedID("127.0.0.1:4171"),
		},
		{
			name:        "IPv6 endpoints",
			args:        []string{"-a", "::1", "-p", "4171", "--ja", "::1", "--jp", "4170"},
			bindAddress: "::1", bindPort: "4171",
			joinAddress: "::1", joinPort: "4170", id: hashedID("[::1]:4171"),
		},
		{
			name:        "explicit identifier",
			args:        []string{"-a", "127.0.0.1", "-p", "4170", "-i", "2a"},
			bindAddress: "127.0.0.1", bindPort: "4170", id: strings.Repeat("\x00", 19) + "\x2a",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, err := chord.ParseConfig(tt.args, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if config.BindAddress != tt.bindAddress || config.BindPort != tt.bindPort ||
				config.JoinAddress != tt.joinAddress || config.JoinPort != tt.joinPort {
				t.Fatalf("bind endpoint = %s port %s, join endpoint = %s port %s",
					config.BindAddress, config.BindPort, config.JoinAddress, config.JoinPort)
			}
			if config.ID != tt.id {
				t.Fatalf("ID = %x, want %x", config.ID, tt.id)
			}
			if err := config.Validate(); err != nil {
				t.Fatalf("parsed config is invalid: %v", err)
			}
		})
	}
}

func TestParseConfigInvalidEndpoints(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"missing bind port", []string{"-a", "127.0.0.1"}},
		{"invalid bind IP", []string{"-a", "not-an-ip", "-p", "4170"}},
		{"combined bind endpoint", []string{"-a", "127.0.0.1:4170", "-p", "4170"}},
		{"negative bind port", []string{"-a", "127.0.0.1", "-p", "-1"}},
		{"large bind port", []string{"-a", "127.0.0.1", "-p", "65536"}},
		{"missing join port", []string{"-a", "127.0.0.1", "-p", "4171", "--ja", "127.0.0.1"}},
		{"missing join IP", []string{"-a", "127.0.0.1", "-p", "4171", "--jp", "4170"}},
		{"zero join port", []string{"-a", "127.0.0.1", "-p", "4171", "--ja", "127.0.0.1", "--jp", "0"}},
		{"own endpoint", []string{"-a", "127.0.0.1", "-p", "4170", "--ja", "127.0.0.1", "--jp", "4170"}},
		{"own IPv6 endpoint", []string{"-a", "::1", "-p", "4170", "--ja", "0:0:0:0:0:0:0:1", "--jp", "4170"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, err := chord.ParseConfig(tt.args, io.Discard)
			if err == nil {
				err = config.Validate()
			}
			if err == nil {
				t.Fatal("expected an invalid endpoint to be rejected")
			}
		})
	}
}

func TestValidateRequiresJoinAddressAndPort(t *testing.T) {
	for _, field := range []string{"address", "port"} {
		t.Run(field, func(t *testing.T) {
			config, err := chord.ParseConfig([]string{"-a", "127.0.0.1", "-p", "4171"}, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if field == "address" {
				config.JoinAddress = "127.0.0.1"
			} else {
				config.JoinPort = "4170"
			}
			if err := config.Validate(); err == nil {
				t.Fatal("expected an incomplete join endpoint to be rejected")
			}
		})
	}
}
