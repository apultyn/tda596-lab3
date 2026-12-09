package chord

import (
	"crypto/sha1"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"slices"
)

type GetFileRequest struct {
	Name string
}

type FileResponse struct {
	Contents string
	Found    bool
	Redirect *NodeRef
}

type GetFileResponse = FileResponse

type StoreFileRequest struct {
	Name     string
	Contents string
}

type TransferFilesRequest struct {
	Files []StoreFileRequest
}

func fileID(name string) ID {
	sum := sha1.Sum([]byte(name))
	return new(big.Int).SetBytes(sum[:])
}

// callFileOwner follows the predecessor of a peer whose range has changed
// since the routing lookup. This covers requests in flight during a join.
func (node *Node) callFileOwner(name, method string, request any) (*NodeRef, FileResponse, error) {
	owner, err := node.find(fileID(name), node.SelfRef.Address)
	if err != nil {
		return nil, FileResponse{}, err
	}

	visited := make(map[string]bool)
	for !visited[owner.Address] && len(visited) < SEARCH_MAX_STEPS {
		visited[owner.Address] = true
		var response FileResponse
		if err := node.call(owner.Address, method, request, &response); err != nil {
			return nil, FileResponse{}, fmt.Errorf("contact %s: %w", owner.Address, err)
		}
		if response.Redirect == nil {
			return owner, response, nil
		}
		if !response.Redirect.isComplete() {
			return nil, FileResponse{}, fmt.Errorf("incomplete file redirect from %s", owner.Address)
		}
		owner = response.Redirect
	}
	return nil, FileResponse{}, errors.New("file ownership changed while routing the request")
}

// fileRedirect checks the ownership bound with fileMu held.
func (node *Node) fileRedirect(name string) *NodeRef {
	node.mu.Lock()
	defer node.mu.Unlock()

	if node.Predecessor.isComplete() &&
		!checkIfInRange(fileID(name), node.Predecessor.ID, node.SelfRef.ID) {
		return node.Predecessor.clone()
	}
	return nil
}

func (service *ChordRPC) GetFile(req GetFileRequest, res *FileResponse) error {
	path, err := storedFilePath(req.Name)
	if err != nil {
		return err
	}

	node := service.node
	node.fileMu.Lock()
	defer node.fileMu.Unlock()

	if redirect := node.fileRedirect(req.Name); redirect != nil {
		*res = FileResponse{Redirect: redirect}
		return nil
	}

	contents, err := node.readStoredFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		*res = FileResponse{}
		return nil
	}
	if err != nil {
		return err
	}
	*res = FileResponse{Contents: string(contents), Found: true}
	return nil
}

func (service *ChordRPC) StoreFile(req StoreFileRequest, res *FileResponse) error {
	path, err := storedFilePath(req.Name)
	if err != nil {
		return err
	}
	node := service.node
	node.fileMu.Lock()
	defer node.fileMu.Unlock()

	*res = FileResponse{Redirect: node.fileRedirect(req.Name)}
	if res.Redirect != nil {
		return nil
	}
	return node.writeStoredFile(path, req.Contents)
}

func (service *ChordRPC) TransferFiles(req TransferFilesRequest, _ *EmptyResponse) error {
	node := service.node
	// A peer may be sending its own handoff while this request arrives.
	// Let the sender retry on its next stabilization pass.
	if !node.fileMu.TryLock() {
		return errors.New("file storage busy")
	}
	defer node.fileMu.Unlock()

	root, err := node.openStorageForWrite()
	if err != nil {
		return err
	}
	defer root.Close()
	for _, file := range req.Files {
		path, err := storedFilePath(file.Name)
		if err != nil {
			return err
		}
		if err := writeStoredFile(root, path, file.Contents); err != nil {
			return err
		}
	}
	return nil
}

// copyFilesTo sends the range (start, candidate.ID] with fileMu held.
// The sender keeps all of its files until the peer acknowledges the batch.
func (node *Node) copyFilesTo(candidate *NodeRef, start ID) ([]string, error) {
	if node.fileDir == "" {
		return nil, nil
	}
	root, err := os.OpenRoot(node.fileDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()

	names, err := storedFileNames(root)
	if err != nil {
		return nil, err
	}
	var paths []string
	var request TransferFilesRequest
	for _, name := range names {
		if !checkIfInRange(fileID(name), start, candidate.ID) {
			continue
		}
		path, err := storedFilePath(name)
		if err != nil {
			return nil, err
		}
		contents, err := root.ReadFile(path)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
		request.Files = append(request.Files, StoreFileRequest{Name: name, Contents: string(contents)})
	}
	if len(paths) == 0 {
		return nil, nil
	}

	var reply EmptyResponse
	if err := node.call(candidate.Address, "Chord.TransferFiles", request, &reply); err != nil {
		return nil, fmt.Errorf("transfer files to %s: %w", candidate.Address, err)
	}
	return paths, nil
}

func (node *Node) removeTransferredFiles(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	root, err := os.OpenRoot(node.fileDir)
	if err != nil {
		return err
	}
	defer root.Close()

	var cleanupErr error
	for _, path := range paths {
		if err := root.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}
	return cleanupErr
}

func storedFilePath(name string) (string, error) {
	if name == "." || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return "", fmt.Errorf("invalid file name %q", name)
	}
	// Keep the original basename and distinguish keys on case-insensitive disks.
	return filepath.Join(fmt.Sprintf("%x", sha1.Sum([]byte(name))), name), nil
}

func (node *Node) readStoredFile(path string) ([]byte, error) {
	root, err := os.OpenRoot(node.fileDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(path)
}

func (node *Node) writeStoredFile(path, contents string) error {
	root, err := node.openStorageForWrite()
	if err != nil {
		return err
	}
	defer root.Close()
	return writeStoredFile(root, path, contents)
}

func (node *Node) openStorageForWrite() (*os.Root, error) {
	if err := os.MkdirAll(node.fileDir, 0700); err != nil {
		return nil, err
	}
	return os.OpenRoot(node.fileDir)
}

func writeStoredFile(root *os.Root, path, contents string) error {
	if err := root.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}

	// Publish only after the complete file has been written and closed.
	temp, err := os.CreateTemp(root.Name(), ".upload-*")
	if err != nil {
		return err
	}
	tempName := filepath.Base(temp.Name())
	defer root.Remove(tempName)
	_, writeErr := temp.WriteString(contents)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return root.Rename(tempName, path)
}

func (node *Node) storedFiles() ([]string, error) {
	node.fileMu.Lock()
	defer node.fileMu.Unlock()

	root, err := os.OpenRoot(node.fileDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return storedFileNames(root)
}

func storedFileNames(root *os.Root) ([]string, error) {
	directories, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, directory := range directories {
		if !directory.IsDir() {
			continue
		}
		entries, err := fs.ReadDir(root.FS(), directory.Name())
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				files = append(files, entry.Name())
			}
		}
	}
	slices.Sort(files)
	return files, nil
}
