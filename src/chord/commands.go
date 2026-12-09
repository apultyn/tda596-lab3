package chord

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Command string

const (
	LookupCmd     Command = "Lookup"
	StoreFileCmd  Command = "StoreFile"
	PrintStateCmd Command = "PrintState"
	ExitCmd       Command = "Exit"
)

// handleCommands reports whether the user explicitly requested node shutdown.
func (node *Node) handleCommands(input io.Reader, output io.Writer) (bool, error) {
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		cmd, arg, err := parseCommand(scanner.Text())
		var response string
		if err == nil {
			switch cmd {
			case "":
				continue
			case ExitCmd:
				return true, nil
			case LookupCmd:
				response, err = node.handleLookupCmd(arg)
			case StoreFileCmd:
				response, err = node.handleStoreFileCmd(arg)
			case PrintStateCmd:
				response, err = node.handlePrintStateCmd()
			}
		}
		if err != nil {
			response = fmt.Sprintf("Error: %v", err)
		}
		if !strings.HasSuffix(response, "\n") {
			response += "\n"
		}
		if _, err := io.WriteString(output, response); err != nil {
			return false, fmt.Errorf("write command output: %w", err)
		}
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("read command input: %w", err)
	}
	return false, nil
}

func parseCommand(line string) (Command, string, error) {
	line = strings.TrimSpace(line)
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", "", nil
	}
	cmd := Command(fields[0])
	arg := strings.TrimSpace(line[len(cmd):])

	switch cmd {
	case LookupCmd, StoreFileCmd:
		if len(arg) >= 2 && arg[0] == '"' && arg[len(arg)-1] == '"' {
			arg = arg[1 : len(arg)-1]
		}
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

func (node *Node) handleLookupCmd(name string) (string, error) {
	owner, file, err := node.callFileOwner(name, "Chord.GetFile", GetFileRequest{Name: name})
	if err != nil {
		return "", fmt.Errorf("lookup %q: %w", name, err)
	}

	result := fmt.Sprintf("Lookup %q\nOwner: %s\n", name, formatNode(owner))
	if !file.Found {
		return result + "File not found.\n", nil
	}
	return result + "Contents:\n" + file.Contents, nil
}

func (node *Node) handleStoreFileCmd(path string) (string, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read local file: %w", err)
	}
	name := filepath.Base(path)
	request := StoreFileRequest{Name: name, Contents: string(contents)}
	owner, _, err := node.callFileOwner(name, "Chord.StoreFile", request)
	if err != nil {
		return "", fmt.Errorf("store %q: %w", name, err)
	}
	return fmt.Sprintf("Stored %q\nOwner: %s\n", name, formatNode(owner)), nil
}

func (node *Node) handlePrintStateCmd() (string, error) {
	files, err := node.storedFiles()
	if err != nil {
		return "", fmt.Errorf("list stored files: %w", err)
	}

	node.mu.Lock()
	successors := slices.Clone(node.Successors)
	fingers := slices.Clone(node.FingerTable)
	node.mu.Unlock()

	var output strings.Builder
	fmt.Fprintf(&output, "Local node: %s\nStored files:\n", formatNode(node.SelfRef))
	if len(files) == 0 {
		fmt.Fprintln(&output, "  (none)")
	}
	for _, file := range files {
		fmt.Fprintf(&output, "  %q\n", file)
	}

	fmt.Fprintln(&output, "Successors:")
	for i, successor := range successors {
		fmt.Fprintf(&output, "  [%d] %s\n", i+1, formatNode(successor))
	}

	fmt.Fprintln(&output, "Finger table:")
	var previous string
	for i := 1; i < len(fingers); i++ {
		info := formatNode(fingers[i])
		if info != previous {
			fmt.Fprintf(&output, "  [%d] %s\n", i, info)
		}
		previous = info
	}
	return output.String(), nil
}

func formatNode(ref *NodeRef) string {
	if !ref.isComplete() {
		return "unavailable"
	}
	ip, port, err := net.SplitHostPort(ref.Address)
	if err != nil {
		return fmt.Sprintf("ID=%040x Address=%s", ref.ID, ref.Address)
	}
	return fmt.Sprintf("ID=%040x IP=%s Port=%s", ref.ID, ip, port)
}
