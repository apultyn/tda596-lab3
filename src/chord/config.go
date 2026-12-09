package chord

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

type ChordConfig struct {
	BindAddress              string
	BindPort                 string
	JoinAddress              string
	JoinPort                 string
	StabilizeInterval        time.Duration
	FixFingersInterval       time.Duration
	CheckPredecessorInterval time.Duration
	SuccessorCount           int
	ID                       string
	RPCTimeout               time.Duration
}

func defaultConfig(address, port string) ChordConfig {
	sum := sha1.Sum([]byte(net.JoinHostPort(address, port)))
	return ChordConfig{
		BindAddress:              address,
		BindPort:                 port,
		StabilizeInterval:        time.Second,
		FixFingersInterval:       300 * time.Millisecond,
		CheckPredecessorInterval: time.Second,
		SuccessorCount:           4,
		ID:                       string(sum[:]),
		RPCTimeout:               time.Second,
	}
}

func validateAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid address %q: %w", address, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("%q must contain a concrete unicast IP address", address)
	}
	value, err := strconv.Atoi(port)
	if err != nil || value < 1 || value > 65535 {
		return fmt.Errorf("port must be in [1,65535]")
	}
	return nil
}

func (config ChordConfig) Validate() error {
	if err := validateAddress(net.JoinHostPort(config.BindAddress, config.BindPort)); err != nil {
		return err
	}
	if (config.JoinAddress == "") != (config.JoinPort == "") {
		return errors.New("join address and port must be specified together")
	}
	if config.JoinAddress != "" {
		if err := validateAddress(net.JoinHostPort(config.JoinAddress, config.JoinPort)); err != nil {
			return fmt.Errorf("join address: %w", err)
		}
		bindPort, _ := strconv.Atoi(config.BindPort)
		joinPort, _ := strconv.Atoi(config.JoinPort)
		if net.ParseIP(config.JoinAddress).Equal(net.ParseIP(config.BindAddress)) && joinPort == bindPort {
			return fmt.Errorf("cannot join your own address")
		}
	}
	for _, interval := range []struct {
		name  string
		value time.Duration
	}{
		{"stabilize", config.StabilizeInterval},
		{"fix fingers", config.FixFingersInterval},
		{"check predecessor", config.CheckPredecessorInterval},
	} {
		if interval.value < time.Millisecond || interval.value > time.Minute {
			return fmt.Errorf("%s interval must be in [1,60000] milliseconds", interval.name)
		}
	}
	if config.SuccessorCount < 1 || config.SuccessorCount > 32 {
		return fmt.Errorf("successor count must be in [1,32]")
	}
	if config.RPCTimeout <= 0 {
		return fmt.Errorf("RPC timeout must be positive")
	}
	return nil
}

func parseID(value string) (string, error) {
	value = strings.TrimPrefix(strings.TrimPrefix(value, "0x"), "0X")
	if len(value) == 0 || len(value) > sha1.Size*2 {
		return "", fmt.Errorf("identifier must contain 1 to 40 hexadecimal digits")
	}
	decoded, err := hex.DecodeString(strings.Repeat("0", sha1.Size*2-len(value)) + value)
	if err != nil {
		return "", fmt.Errorf("invalid hexadecimal identifier: %w", err)
	}

	return string(decoded), nil
}

func ParseConfig(args []string, stderr io.Writer) (ChordConfig, error) {
	flags := flag.NewFlagSet("chord", flag.ContinueOnError)
	flags.SetOutput(stderr)
	address := flags.String("a", "", "IP address to bind and advertise (required)")
	port := flags.Int("p", 0, "TCP port to bind (required)")
	joinAddress := flags.String("ja", "", "IP address of an existing ring member")
	joinPort := flags.Int("jp", 0, "TCP port of an existing ring member")
	stabilize := flags.Int("ts", 1000, "stabilize interval in milliseconds [1,60000]")
	fixFingers := flags.Int("tff", 300, "fix fingers interval in milliseconds [1,60000]")
	checkPredecessor := flags.Int("tcp", 1000, "check predecessor interval in milliseconds [1,60000]")
	successors := flags.Int("r", 4, "number of successors [1,32]")
	identifier := flags.String("i", "", "override SHA-1 ID with 1 to 40 hexadecimal digits")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: chord -a IP -p PORT [--ja IP --jp PORT] [options]")
		flags.PrintDefaults()
		fmt.Fprintln(stderr, "Commands on stdin: Lookup <filename>, StoreFile <path>, PrintState, Exit")
	}
	if err := flags.Parse(args); err != nil {
		return ChordConfig{}, err
	}
	if flags.NArg() != 0 {
		return ChordConfig{}, errors.New("unexpected positional arguments")
	}

	if *address == "" || *port == 0 {
		return ChordConfig{}, errors.New("both -a and -p are required")
	}

	provided := make(map[string]bool)
	flags.Visit(func(f *flag.Flag) { provided[f.Name] = true })
	if provided["ja"] != provided["jp"] {
		return ChordConfig{}, errors.New("--ja and --jp must be specified together")
	}
	for _, value := range []int{*stabilize, *fixFingers, *checkPredecessor} {
		if value < 1 || value > 60000 {
			return ChordConfig{}, errors.New("maintenance intervals must be in [1,60000] milliseconds")
		}
	}
	config := defaultConfig(*address, strconv.Itoa(*port))
	config.StabilizeInterval = time.Duration(*stabilize) * time.Millisecond
	config.FixFingersInterval = time.Duration(*fixFingers) * time.Millisecond
	config.CheckPredecessorInterval = time.Duration(*checkPredecessor) * time.Millisecond
	config.SuccessorCount = *successors
	if provided["ja"] {
		config.JoinAddress = *joinAddress
		config.JoinPort = strconv.Itoa(*joinPort)
		if err := validateAddress(net.JoinHostPort(config.JoinAddress, config.JoinPort)); err != nil {
			return config, err
		}
	}
	if provided["i"] {
		id, err := parseID(*identifier)
		if err != nil {
			return config, err
		}
		config.ID = id
	}
	return config, nil
}
