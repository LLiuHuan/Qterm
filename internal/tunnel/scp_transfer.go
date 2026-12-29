package tunnel

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"changeme/internal/model"
	"golang.org/x/crypto/ssh"
)

type SCPFileSystem struct {
	client *ssh.Client
}

var (
	ErrSCPTransferUnsupported = errors.New("SCP transfer only supports a single regular file")

	ErrSCPProtocol = errors.New("invalid SCP protocol message")
)

const (
	scpControlTimeout    = 30 * time.Second
	scpControlLineLimit  = 4096
	scpCopyBufferSize    = 32 * 1024
	scpUploadTempPattern = ".qterm-scp-%s.part"
)

func (c *Connection) OpenSCPTransfer(ctx context.Context) (*SCPFileSystem, error) {
	if ctx == nil {
		return nil, errors.New("SCP transfer context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil || c.client == nil {
		return nil, ErrFileSystemNotReady
	}
	return &SCPFileSystem{client: c.client}, nil
}

func (f *SCPFileSystem) Close() error { return nil }

func (f *SCPFileSystem) ReadDirContext(context.Context, string) ([]fs.FileInfo, error) {
	return nil, ErrSCPTransferUnsupported
}

func (f *SCPFileSystem) StatContext(context.Context, string) (fs.FileInfo, error) {
	return nil, ErrSCPTransferUnsupported
}

func (f *SCPFileSystem) UploadFileContext(
	ctx context.Context,
	localPath string,
	remotePath string,
	expectedSize int64,
	overwrite bool,
	progress func(int64) error,
) error {
	if ctx == nil {
		return errors.New("SCP transfer context is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f == nil || f.client == nil {
		return ErrFileSystemNotReady
	}
	source, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("open local SCP upload source: %w", err)
	}
	defer func() { _ = source.Close() }()
	info, err := source.Stat()
	if err != nil {
		return fmt.Errorf("inspect local SCP upload source: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() != expectedSize {
		return ErrSCPTransferUnsupported
	}
	remote, err := model.NormalizeRemotePath(remotePath)
	if err != nil {
		return err
	}
	if !overwrite {
		exists, err := f.remotePathExists(ctx, remote)
		if err != nil {
			return err
		}
		if exists {
			return fs.ErrExist
		}
	}

	temporary, err := scpTemporaryPath(remote)
	if err != nil {
		return err
	}
	uploadErr := f.uploadToTemporary(ctx, source, temporary, info.Size(), progress)
	if uploadErr != nil {
		f.removeRemoteFileQuietly(ctx, temporary)
		return uploadErr
	}

	if !overwrite {
		exists, err := f.remotePathExists(ctx, remote)
		if err != nil {
			f.removeRemoteFileQuietly(ctx, temporary)
			return err
		}
		if exists {
			f.removeRemoteFileQuietly(ctx, temporary)
			return fs.ErrExist
		}
	}
	if err := f.commitRemoteTemporary(ctx, temporary, remote); err != nil {
		f.removeRemoteFileQuietly(ctx, temporary)
		return err
	}
	return nil
}

func (f *SCPFileSystem) DownloadFileContext(
	ctx context.Context,
	remotePath string,
	localPath string,
	expectedSize int64,
	overwrite bool,
	progress func(int64) error,
) error {
	if ctx == nil {
		return errors.New("SCP transfer context is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f == nil || f.client == nil {
		return ErrFileSystemNotReady
	}
	remote, err := model.NormalizeRemotePath(remotePath)
	if err != nil {
		return err
	}
	if !overwrite {
		if _, err := os.Lstat(localPath); err == nil {
			return fs.ErrExist
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	temporary, err := os.CreateTemp(filepath.Dir(localPath), ".qterm-download-*.part")
	if err != nil {
		return fmt.Errorf("create local SCP download temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	closed := false
	committed := false
	defer func() {
		if !closed {
			_ = temporary.Close()
		}
		if !committed {
			_ = os.Remove(temporaryPath)
		}
	}()

	channel, err := openSCPTransferChannel(ctx, f.client, "scp -f "+quotePOSIXShellArgument(remote))
	if err != nil {
		return err
	}
	defer channel.abort()

	size, err := scpDownloadFile(ctx, channel.reader, channel.writer, temporary, path.Base(remote), expectedSize, progress)
	if err != nil {
		return err
	}
	if size != expectedSize {
		return fmt.Errorf("SCP download size mismatch: got %d bytes, want %d", size, expectedSize)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync local SCP download temporary file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close local SCP download temporary file: %w", err)
	}
	closed = true
	if err := channel.finish(ctx); err != nil {
		return err
	}

	if overwrite {
		if err := os.Rename(temporaryPath, localPath); err != nil {
			return fmt.Errorf("replace local SCP download destination: %w", err)
		}
	} else {
		if err := os.Link(temporaryPath, localPath); err != nil {
			return err
		}
		_ = os.Remove(temporaryPath)
	}
	committed = true
	return nil
}

func (f *SCPFileSystem) uploadToTemporary(
	ctx context.Context,
	source io.Reader,
	temporary string,
	size int64,
	progress func(int64) error,
) error {
	channel, err := openSCPTransferChannel(ctx, f.client, "scp -t "+quotePOSIXShellArgument(temporary))
	if err != nil {
		return err
	}
	defer channel.abort()
	if err := scpUploadFile(ctx, channel.reader, channel.writer, source, size, path.Base(temporary), progress); err != nil {
		return err
	}
	return channel.finish(ctx)
}

func (f *SCPFileSystem) remotePathExists(ctx context.Context, remotePath string) (bool, error) {
	command := "test -e " + quotePOSIXShellArgument(remotePath)
	code, err := f.runControlCommand(ctx, command)
	if err != nil {
		return false, fmt.Errorf("probe remote path for SCP upload: %w", err)
	}
	switch code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, fmt.Errorf("probe remote path for SCP upload: remote test exited with status %d", code)
	}
}

func (f *SCPFileSystem) commitRemoteTemporary(ctx context.Context, temporary, remotePath string) error {
	command := "mv -f -- " + quotePOSIXShellArgument(temporary) + " " + quotePOSIXShellArgument(remotePath)
	code, err := f.runControlCommand(ctx, command)
	if err != nil {
		return fmt.Errorf("commit remote SCP upload: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("commit remote SCP upload: remote mv exited with status %d", code)
	}
	return nil
}

func (f *SCPFileSystem) removeRemoteFileQuietly(ctx context.Context, remotePath string) {
	command := "rm -f -- " + quotePOSIXShellArgument(remotePath)
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), scpControlTimeout)
	defer cancel()
	code, err := f.runControlCommand(cleanupCtx, command)
	if err != nil {
		slog.Warn("remove remote SCP temporary file failed", "operation", "scp-remove-temporary", "err", err)
		return
	}
	if code != 0 {
		slog.Warn("remove remote SCP temporary file exited non-zero", "operation", "scp-remove-temporary", "exitCode", code)
	}
}

func (f *SCPFileSystem) runControlCommand(ctx context.Context, command string) (int, error) {
	commandCtx, cancel := context.WithTimeout(ctx, scpControlTimeout)
	defer cancel()
	code, err := (sshCommandExecutor{client: f.client}).execute(commandCtx, command, io.Discard)
	if err != nil {
		if ctxErr := commandCtx.Err(); ctxErr != nil {
			return -1, ctxErr
		}
		return -1, err
	}
	return code, nil
}

type scpTransferChannel struct {
	session *ssh.Session
	writer  io.WriteCloser
	reader  *bufio.Reader
	stop    func() bool
}

func openSCPTransferChannel(ctx context.Context, client *ssh.Client, command string) (*scpTransferChannel, error) {
	session, err := openCommandChannel(ctx, client)
	if err != nil {
		return nil, err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open SCP remote input: %w", err)
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open SCP remote output: %w", err)
	}
	session.Stderr = io.Discard
	stop := context.AfterFunc(ctx, func() { _ = session.Close() })
	if err := session.Start(command); err != nil {
		stop()
		_ = session.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("start SCP remote command: %w", err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		stop()
		_ = session.Close()
		return nil, ctxErr
	}
	return &scpTransferChannel{
		session: session,
		writer:  stdin,
		reader:  bufio.NewReader(stdout),
		stop:    stop,
	}, nil
}

func (c *scpTransferChannel) abort() {
	c.stop()
	_ = c.writer.Close()
	_ = c.session.Close()
}

func (c *scpTransferChannel) finish(ctx context.Context) error {
	_ = c.writer.Close()
	err := c.session.Wait()
	c.stop()
	_ = c.session.Close()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return fmt.Errorf("SCP remote command failed: %w", err)
	}
	return nil
}

const scpControlHeaderPrefix = 'C'

func scpUploadFile(
	ctx context.Context,
	r *bufio.Reader,
	w io.Writer,
	source io.Reader,
	size int64,
	name string,
	progress func(int64) error,
) error {
	if err := readSCPAck(r); err != nil {
		return scpContextError(ctx, err)
	}
	if _, err := fmt.Fprintf(w, "C%04o %d %s\n", 0o644, size, name); err != nil {
		return scpContextError(ctx, err)
	}
	if err := readSCPAck(r); err != nil {
		return scpContextError(ctx, err)
	}

	buffer := make([]byte, scpCopyBufferSize)
	written := int64(0)
	for written < size {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := buffer
		if remaining := size - written; remaining < int64(len(chunk)) {
			chunk = chunk[:remaining]
		}
		n, readErr := source.Read(chunk)
		if n > 0 {
			if _, err := writeAll(w, chunk[:n]); err != nil {
				return scpContextError(ctx, err)
			}
			written += int64(n)
			if progress != nil {
				if err := progress(written); err != nil {
					return err
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return readErr
		}
	}
	if written != size {
		return fmt.Errorf("SCP upload source size mismatch: read %d bytes, want %d", written, size)
	}
	if _, err := writeAll(w, []byte{0}); err != nil {
		return scpContextError(ctx, err)
	}
	if err := readSCPAck(r); err != nil {
		return scpContextError(ctx, err)
	}
	return nil
}

func scpDownloadFile(
	ctx context.Context,
	r *bufio.Reader,
	w io.Writer,
	dst io.Writer,
	expectedName string,
	expectedSize int64,
	progress func(int64) error,
) (int64, error) {
	header, err := readSCPHeader(r, expectedName, expectedSize)
	if err != nil {
		return 0, scpContextError(ctx, err)
	}
	if _, err := w.Write([]byte{0}); err != nil {
		return 0, scpContextError(ctx, err)
	}
	buffer := make([]byte, scpCopyBufferSize)
	received := int64(0)
	for received < header.size {
		if err := ctx.Err(); err != nil {
			return received, err
		}
		chunk := buffer
		if remaining := header.size - received; remaining < int64(len(chunk)) {
			chunk = chunk[:remaining]
		}
		n, readErr := r.Read(chunk)
		if n > 0 {
			if _, err := dst.Write(chunk[:n]); err != nil {
				return received, err
			}
			received += int64(n)
			if progress != nil {
				if err := progress(received); err != nil {
					return received, err
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) && received == header.size {
				break
			}
			return received, scpContextError(ctx, readErr)
		}
	}
	if received != header.size {
		return received, fmt.Errorf("SCP download ended after %d of %d bytes", received, header.size)
	}
	if err := readSCPAck(r); err != nil {
		return received, scpContextError(ctx, err)
	}
	if _, err := w.Write([]byte{0}); err != nil {
		return received, scpContextError(ctx, err)
	}
	return received, nil
}

type scpHeader struct {
	name string
	size int64
}

func readSCPHeader(r *bufio.Reader, expectedName string, expectedSize int64) (scpHeader, error) {
	line, err := readSCPControlLine(r)
	if err != nil {
		return scpHeader{}, err
	}
	if len(line) == 0 || line[0] != scpControlHeaderPrefix {
		return scpHeader{}, fmt.Errorf("%w: expected C record", ErrSCPProtocol)
	}
	if len(line) < 6 {
		return scpHeader{}, fmt.Errorf("%w: C record is too short", ErrSCPProtocol)
	}
	modeValue := line[1:5]
	for _, ch := range modeValue {
		if ch < '0' || ch > '7' {
			return scpHeader{}, fmt.Errorf("%w: invalid file mode", ErrSCPProtocol)
		}
	}
	rest := line[5:]
	if len(rest) == 0 || rest[0] != ' ' {
		return scpHeader{}, fmt.Errorf("%w: mode is not delimited", ErrSCPProtocol)
	}
	rest = rest[1:]
	space := strings.IndexByte(rest, ' ')
	if space <= 0 {
		return scpHeader{}, fmt.Errorf("%w: size is not delimited", ErrSCPProtocol)
	}
	size, err := strconv.ParseInt(rest[:space], 10, 64)
	if err != nil || size < 0 {
		return scpHeader{}, fmt.Errorf("%w: invalid size", ErrSCPProtocol)
	}
	name := rest[space+1:]
	if err := validateSCPTransferName(name); err != nil {
		return scpHeader{}, err
	}
	if expectedName != "" && name != expectedName {
		return scpHeader{}, fmt.Errorf("%w: unexpected file name", ErrSCPProtocol)
	}
	if expectedSize >= 0 && size != expectedSize {
		return scpHeader{}, fmt.Errorf("SCP download size mismatch: remote reports %d bytes, want %d", size, expectedSize)
	}
	return scpHeader{name: name, size: size}, nil
}

func validateSCPTransferName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("%w: invalid file name", ErrSCPProtocol)
	}
	return nil
}

func readSCPControlLine(r *bufio.Reader) (string, error) {
	line, err := readSCPBoundedLine(r)
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(line, "\r\n") {
		return "", fmt.Errorf("%w: invalid control record terminator", ErrSCPProtocol)
	}
	return strings.TrimSuffix(line, "\n"), nil
}

func readSCPBoundedLine(r *bufio.Reader) (string, error) {
	line := make([]byte, 0, min(scpControlLineLimit, 256))
	for {
		fragment, err := r.ReadSlice('\n')
		if len(line)+len(fragment) > scpControlLineLimit {
			return "", fmt.Errorf("%w: control line too long", ErrSCPProtocol)
		}
		line = append(line, fragment...)
		if err == nil {
			return string(line), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return string(line), err
	}
}

func readSCPAck(r *bufio.Reader) error {
	b, err := r.ReadByte()
	if err != nil {
		return err
	}
	switch b {
	case 0:
		return nil
	case 1, 2:
		line, readErr := readSCPBoundedLine(r)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}
		message := strings.TrimSpace(strings.TrimSuffix(line, "\n"))
		if message == "" {
			return fmt.Errorf("SCP remote reported an error")
		}
		return fmt.Errorf("SCP remote reported an error: %s", message)
	default:
		return fmt.Errorf("%w: unexpected acknowledgement 0x%02x", ErrSCPProtocol, b)
	}
}

func writeAll(w io.Writer, data []byte) (int, error) {
	written := 0
	for written < len(data) {
		n, err := w.Write(data[written:])
		written += n
		if err != nil {
			return written, err
		}
		if n == 0 {
			return written, io.ErrShortWrite
		}
	}
	return written, nil
}

func scpContextError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return err
}

func scpTemporaryPath(remotePath string) (string, error) {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", fmt.Errorf("generate remote SCP temporary name: %w", err)
	}
	name := fmt.Sprintf(scpUploadTempPattern, hex.EncodeToString(suffix[:]))
	temporary := path.Join(path.Dir(remotePath), name)
	return model.NormalizeRemotePath(temporary)
}
