package chord

import (
	"bufio"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
)

// Information needed to indentify and contact a Chord node
type NodeRef struct {
	// Concatenation of ip and port: "<IP>:<Port>"
	Address string
	ID      *big.Int
}

// The state of a Chord node
type Node struct {
	SelfRef     NodeRef
	Successors  []NodeRef
	Predecessor *NodeRef
	FingerTable []NodeRef

	Files map[string]string
}

type Command string

const (
	LookupCmd     Command = "Lookup"
	StoreFileCmd  Command = "StoreFile"
	PrintStateCmd Command = "PrintState"
	ExitCmd       Command = "Exit"
)

func (node *Node) Listen(address string, port string) error {
	listener, err := net.Listen("tcp", net.JoinHostPort(address, port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()

	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}

		go handle(conn)
	}

}

func handle(conn net.Conn) error {
	defer conn.Close()

	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		cmd, arg, err := parseCommand(scanner.Text())
		if err != nil {
			return fmt.Errorf("parse command: %w", err)
		}
		if cmd == "" {
			continue
		}
		switch cmd {
		case ExitCmd:
			return nil
		case LookupCmd:
			err = handleLookupCmd(arg)
		case StoreFileCmd:
			err = handleStoreFileCmd(arg)
		case PrintStateCmd:
			err = handlePrintStateCmd()
		}

		if err != nil {
			return fmt.Errorf("command error: %w", err)
		}

	}
	return scanner.Err()
}

func parseCommand(line string) (Command, string, error) {
	line = strings.TrimSpace(line)
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", "", nil
	}

	cmd := Command(fields[0])
	arg := strings.TrimSpace(line[len(fields[0]):])

	switch cmd {
	case LookupCmd, StoreFileCmd:
		if arg == "" {
			return "", "", fmt.Errorf("%s requires a filename or path", cmd)
		}
	case PrintStateCmd, ExitCmd:
		if arg != "" {
			return "", "", fmt.Errorf("%s takes no arguments", cmd)
		}
	default:
		return "", "", fmt.Errorf("unknown command %q", cmd)
	}

	return cmd, arg, nil
}

func call(address string, method string, request interface{}, reply interface{}) error {
	return nil
}

func Create(config ChordConfig) (*Node, error) {
	return &Node{}, nil
}

func Join(config ChordConfig) (*Node, error) {
	return &Node{}, nil
}

func handleLookupCmd(path string) error { return nil }

func handleStoreFileCmd(path string) error { return nil }

func handlePrintStateCmd() error { return nil }
