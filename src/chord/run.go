package chord

import (
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

func Run(args []string, stderr io.Writer) error {
	chordConfig, err := ParseConfig(args, stderr)
	if err != nil {
		return err
	}

	if err := chordConfig.Validate(); err != nil {
		return err
	}

	var node *Node
	if chordConfig.JoinAddress == "" {
		node, err = CreateChord(&chordConfig)
	} else {
		node, err = JoinChord(&chordConfig)
	}
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", node.SelfRef.Address)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()

	done := make(chan struct{})
	defer close(done)

	go func() {
		stabilize := time.NewTicker(chordConfig.StabilizeInterval)
		fixFingers := time.NewTicker(chordConfig.FixFingersInterval)
		checkPredecessor := time.NewTicker(chordConfig.CheckPredecessorInterval)
		defer stabilize.Stop()
		defer fixFingers.Stop()
		defer checkPredecessor.Stop()

		for {
			select {
			case <-done:
				return
			case <-stabilize.C:
				if err := node.HandleStabilize(); err != nil {
					fmt.Fprintln(stderr, err)
				}
			case <-fixFingers.C:
				if err := node.HandleFixFingers(); err != nil {
					fmt.Fprintln(stderr, err)
				}
			case <-checkPredecessor.C:
				node.HandleCheckPredecessor()
			}
		}
	}()
	go func() {
		exit, err := node.handleCommands(os.Stdin, os.Stdout)
		if err != nil {
			fmt.Fprintln(stderr, err)
		}
		if exit {
			listener.Close()
		}
	}()

	return node.serve(listener)
}
