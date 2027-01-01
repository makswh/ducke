package remote

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gamevault/pkg/config"
	"gamevault/pkg/geoip"

	"github.com/jlaffaye/ftp"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

var globalCountryFilter atomic.Pointer[geoip.CountryFilter]

// SetCountryFilter configures the shared GeoIP filter for all FTP/FTPS/SFTP connections.
func SetCountryFilter(f *geoip.CountryFilter) {
	globalCountryFilter.Store(f)
}

func dialRemoteTCP(network, addr string, timeout time.Duration) (net.Conn, error) {
	if cf := globalCountryFilter.Load(); cf != nil && cf.IsActive() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		return cf.DialContextFor(geoip.SubsystemFTP)(ctx, network, addr)
	}
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 15 * time.Second}
	return dialer.Dial(network, addr)
}

// ScanProgressCallback reports progress during repository scanning
type ScanProgressCallback func(foundCount int, currentPath string)

// RemoteClient is the common interface for SFTP / FTP access
type RemoteClient interface {
	Connect(cfg config.ServerConfig) error
	Close() error
	ScanRepository(rootPath string) ([]RemoteItem, error)
	ScanRepositoryProgress(rootPath string, cb ScanProgressCallback) ([]RemoteItem, error)
	ListDirectory(dirPath string) ([]RemoteItem, error)
	OpenRead(remoteFilePath string, offset int64) (io.ReadCloser, int64, error)
	GetFileSize(remoteFilePath string) (int64, error)
	ListFilesRecursive(dirPath string) ([]RemoteFileEntry, error)
}

// RemoteFileEntry represents a file in a remote directory tree
type RemoteFileEntry struct {
	RelativePath string `json:"relativePath"`
	FullPath     string `json:"fullPath"`
	SizeBytes    int64  `json:"sizeBytes"`
	ModTime      int64  `json:"modTime"`
}

// ClientFactory creates the appropriate client based on protocol
func NewRemoteClient(protocol string) RemoteClient {
	proto := strings.ToLower(strings.TrimSpace(protocol))
	if proto == "ftp" || proto == "ftps" {
		return &FTPClient{}
	}
	return &SFTPClient{}
}

// ==========================================
// SFTP Client Implementation
// ==========================================

type SFTPClient struct {
	mu         sync.Mutex
	sshClient  *ssh.Client
	sftpClient *sftp.Client
	config     config.ServerConfig
}

func (s *SFTPClient) Connect(cfg config.ServerConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg = config.SanitizeServerConfig(cfg)
	s.config = cfg
	sshConfig := &ssh.ClientConfig{
		User: cfg.User,
		Auth: []ssh.AuthMethod{
			ssh.Password(cfg.Password),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         12 * time.Second,
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	rawConn, err := dialRemoteTCP("tcp", addr, 12*time.Second)
	if err != nil {
		return fmt.Errorf("SFTP connection failed to %s: %w", addr, err)
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshConfig)
	if err != nil {
		_ = rawConn.Close()
		return fmt.Errorf("SFTP SSH handshake failed to %s: %w", addr, err)
	}
	conn := ssh.NewClient(sshConn, chans, reqs)

	sc, err := sftp.NewClient(conn)
	if err != nil {
		conn.Close()
		return fmt.Errorf("SFTP client initialization failed: %w", err)
	}

	s.sshClient = conn
	s.sftpClient = sc
	return nil
}

func (s *SFTPClient) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sftpClient != nil {
		_ = s.sftpClient.Close()
		s.sftpClient = nil
	}
	if s.sshClient != nil {
		_ = s.sshClient.Close()
		s.sshClient = nil
	}
	return nil
}

func (s *SFTPClient) ListDirectory(dirPath string) ([]RemoteItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sftpClient == nil {
		return nil, fmt.Errorf("SFTP client is not connected")
	}

	files, err := s.sftpClient.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read remote directory %s: %w", dirPath, err)
	}

	var items []RemoteItem
	for _, f := range files {
		name := f.Name()
		if name == "." || name == ".." || strings.HasPrefix(name, ".") {
			continue
		}

		fullPath := path.Join(dirPath, name)
		item := ParseFolderName(name, fullPath, f.IsDir())
		if !f.IsDir() {
			item.SizeBytes = f.Size()
		}
		items = append(items, item)
	}

	return items, nil
}

func (s *SFTPClient) ScanRepository(rootPath string) ([]RemoteItem, error) {
	return scanClientRepository(s, rootPath, nil)
}

func (s *SFTPClient) ScanRepositoryProgress(rootPath string, cb ScanProgressCallback) ([]RemoteItem, error) {
	return scanClientRepository(s, rootPath, cb)
}

func (s *SFTPClient) OpenRead(remoteFilePath string, offset int64) (io.ReadCloser, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sftpClient == nil {
		return nil, 0, fmt.Errorf("SFTP client not connected")
	}

	file, err := s.sftpClient.Open(remoteFilePath)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to open remote file %s: %w", remoteFilePath, err)
	}

	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, fmt.Errorf("failed to stat remote file %s: %w", remoteFilePath, err)
	}

	if offset > 0 {
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			file.Close()
			return nil, 0, fmt.Errorf("failed to seek remote file to offset %d: %w", offset, err)
		}
	}

	return file, stat.Size(), nil
}

func (s *SFTPClient) GetFileSize(remoteFilePath string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sftpClient == nil {
		return 0, fmt.Errorf("SFTP client not connected")
	}

	stat, err := s.sftpClient.Stat(remoteFilePath)
	if err != nil {
		return 0, err
	}
	return stat.Size(), nil
}

func (s *SFTPClient) ListFilesRecursive(dirPath string) ([]RemoteFileEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sftpClient == nil {
		return nil, fmt.Errorf("SFTP client not connected")
	}

	var results []RemoteFileEntry
	walker := s.sftpClient.Walk(dirPath)
	for walker.Step() {
		if err := walker.Err(); err != nil {
			continue
		}
		stat := walker.Stat()
		if stat == nil || stat.IsDir() {
			continue
		}

		fullPath := walker.Path()
		relPath := strings.TrimPrefix(fullPath, dirPath)
		relPath = strings.TrimPrefix(relPath, "/")
		relPath = strings.TrimPrefix(relPath, "\\")
		relPath = filepath.FromSlash(relPath)

		results = append(results, RemoteFileEntry{
			RelativePath: relPath,
			FullPath:     fullPath,
			SizeBytes:    stat.Size(),
			ModTime:      stat.ModTime().Unix(),
		})
	}

	return results, nil
}

// ==========================================
// FTP / FTPS Client Implementation
// ==========================================

type FTPClient struct {
	mu        sync.Mutex
	ftpClient *ftp.ServerConn
	config    config.ServerConfig
}

func dialRemoteTLS(network, addr string, timeout time.Duration, tlsCfg *tls.Config) (net.Conn, error) {
	raw, err := dialRemoteTCP(network, addr, timeout)
	if err != nil {
		return nil, err
	}
	cfg := tlsCfg.Clone()
	if cfg == nil {
		cfg = &tls.Config{}
	}
	if cfg.ServerName == "" {
		if host, _, splitErr := net.SplitHostPort(addr); splitErr == nil {
			cfg.ServerName = host
		}
	}
	tlsConn := tls.Client(raw, cfg)
	_ = tlsConn.SetDeadline(time.Now().Add(timeout))
	if err := tlsConn.Handshake(); err != nil {
		_ = raw.Close()
		return nil, err
	}
	_ = tlsConn.SetDeadline(time.Time{})
	return tlsConn, nil
}

func dialFTPConn(addr string, cfg config.ServerConfig, baseOpts []ftp.DialOption) (*ftp.ServerConn, error) {
	makeImplicitOpts := func(tlsCfg *tls.Config, timeout time.Duration) []ftp.DialOption {
		opts := make([]ftp.DialOption, 0, len(baseOpts)+3)
		opts = append(opts, baseOpts...)
		opts = append(opts,
			ftp.DialWithTimeout(timeout),
			ftp.DialWithTLS(tlsCfg),
			ftp.DialWithDialFunc(func(network, address string) (net.Conn, error) {
				return dialRemoteTLS(network, address, timeout, tlsCfg)
			}),
		)
		return opts
	}

	if cfg.Port == 990 || strings.EqualFold(cfg.Protocol, "ftps") {
		tlsCfg := &tls.Config{InsecureSkipVerify: true}
		if cfg.Port == 990 {
			c, err := ftp.Dial(addr, makeImplicitOpts(tlsCfg, 10*time.Second)...)
			if err != nil {
				return nil, fmt.Errorf("FTPS implicit TLS handshake failed (plaintext FTP fallback disabled): %w", err)
			}
			return c, nil
		}
		explicitOpts := append([]ftp.DialOption{ftp.DialWithExplicitTLS(tlsCfg)}, baseOpts...)
		c, expErr := ftp.Dial(addr, explicitOpts...)
		if expErr == nil {
			return c, nil
		}
		if c2, impErr := ftp.Dial(addr, makeImplicitOpts(tlsCfg, 10*time.Second)...); impErr == nil {
			return c2, nil
		}
		return nil, fmt.Errorf("FTPS TLS handshake failed (plaintext FTP fallback disabled): %w", expErr)
	}

	c, err := ftp.Dial(addr, baseOpts...)
	if err == nil {
		return c, nil
	}
	tlsCfg := &tls.Config{InsecureSkipVerify: true}
	return ftp.Dial(addr, makeImplicitOpts(tlsCfg, 4*time.Second)...)
}

func (f *FTPClient) Connect(cfg config.ServerConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	cfg = config.SanitizeServerConfig(cfg)
	f.config = cfg
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))

	dialer := net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 15 * time.Second,
	}

	baseOpts := []ftp.DialOption{
		ftp.DialWithDialer(dialer),
		ftp.DialWithDialFunc(func(network, address string) (net.Conn, error) {
			return dialRemoteTCP(network, address, 10*time.Second)
		}),
		ftp.DialWithTimeout(10 * time.Second),
		ftp.DialWithDisabledEPSV(true),
		ftp.DialWithTrustPasvIP(false),
		ftp.DialWithShutTimeout(5 * time.Second),
	}

	c, err := dialFTPConn(addr, cfg, baseOpts)
	if err != nil {
		return fmt.Errorf("FTP connection failed to %s: %w", addr, err)
	}

	loginErr := c.Login(cfg.User, cfg.Password)
	if loginErr != nil {
		loginOk := false
		if strings.EqualFold(cfg.User, "anonymous") || cfg.User == "" {
			fallbacks := []string{"anonymous@", "", "guest@", "anonymous"}
			for _, altPass := range fallbacks {
				if altPass == cfg.Password {
					continue
				}
				_ = c.Quit()
				retryConn, retryErr := dialFTPConn(addr, cfg, baseOpts)
				if retryErr == nil && retryConn != nil {
					if retryConn.Login("anonymous", altPass) == nil {
						c = retryConn
						loginOk = true
						break
					}
					_ = retryConn.Quit()
				}
			}
		}
		if !loginOk {
			_ = c.Quit()
			return fmt.Errorf("FTP login failed for user %s: %w", cfg.User, loginErr)
		}
	}

	f.ftpClient = c
	return nil
}

func (f *FTPClient) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.ftpClient != nil {
		_ = f.ftpClient.Quit()
		f.ftpClient = nil
	}
	return nil
}

func (f *FTPClient) ListDirectory(dirPath string) ([]RemoteItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.ftpClient == nil {
		return nil, fmt.Errorf("FTP client not connected")
	}

	entries, err := f.ftpClient.List(dirPath)
	if err != nil {
		return nil, fmt.Errorf("FTP list directory failed for %s: %w", dirPath, err)
	}

	var items []RemoteItem
	for _, entry := range entries {
		name := entry.Name
		if name == "." || name == ".." || strings.HasPrefix(name, ".") {
			continue
		}

		isDir := entry.Type == ftp.EntryTypeFolder
		fullPath := path.Join(dirPath, name)
		item := ParseFolderName(name, fullPath, isDir)
		if !isDir {
			item.SizeBytes = int64(entry.Size)
		}
		items = append(items, item)
	}

	return items, nil
}

func (f *FTPClient) ScanRepository(rootPath string) ([]RemoteItem, error) {
	return scanClientRepository(f, rootPath, nil)
}

func (f *FTPClient) ScanRepositoryProgress(rootPath string, cb ScanProgressCallback) ([]RemoteItem, error) {
	return scanClientRepository(f, rootPath, cb)
}

func (f *FTPClient) OpenRead(remoteFilePath string, offset int64) (io.ReadCloser, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.ftpClient == nil {
		return nil, 0, fmt.Errorf("FTP client not connected")
	}

	// Query FileSize BEFORE RETR (RFC 959 command sequence compliance)
	var size int64
	if sz, err := f.ftpClient.FileSize(remoteFilePath); err == nil && sz > 0 {
		size = sz
	}

	var reader *ftp.Response
	var err error

	if offset > 0 {
		reader, err = f.ftpClient.RetrFrom(remoteFilePath, uint64(offset))
	} else {
		reader, err = f.ftpClient.Retr(remoteFilePath)
	}

	if err != nil {
		return nil, 0, fmt.Errorf("FTP retr failed for %s: %w", remoteFilePath, err)
	}

	return reader, size, nil
}

func (f *FTPClient) GetFileSize(remoteFilePath string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.ftpClient == nil {
		return 0, fmt.Errorf("FTP client not connected")
	}

	return f.ftpClient.FileSize(remoteFilePath)
}

func (f *FTPClient) ListFilesRecursive(dirPath string) ([]RemoteFileEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.ftpClient == nil {
		return nil, fmt.Errorf("FTP client not connected")
	}

	var results []RemoteFileEntry
	var walk func(currentPath string) error

	walk = func(currentPath string) error {
		entries, err := f.ftpClient.List(currentPath)
		if err != nil {
			return err
		}

		for _, entry := range entries {
			if entry.Name == "." || entry.Name == ".." {
				continue
			}
			fullPath := path.Join(currentPath, entry.Name)
			if entry.Type == ftp.EntryTypeFolder {
				_ = walk(fullPath)
			} else {
				relPath := strings.TrimPrefix(fullPath, dirPath)
				relPath = strings.TrimPrefix(relPath, "/")
				relPath = strings.TrimPrefix(relPath, "\\")
				relPath = filepath.FromSlash(relPath)
				results = append(results, RemoteFileEntry{
					RelativePath: relPath,
					FullPath:     fullPath,
					SizeBytes:    int64(entry.Size),
					ModTime:      entry.Time.Unix(),
				})
			}
		}
		return nil
	}

	if err := walk(dirPath); err != nil {
		return nil, err
	}

	return results, nil
}

// TestServerConnection tests whether an SFTP or FTP connection is reachable with auto-fallback
func TestServerConnection(cfg config.ServerConfig) (string, error) {
	cfg = config.SanitizeServerConfig(cfg)

	// First try configured protocol
	client := NewRemoteClient(cfg.Protocol)
	err := client.Connect(cfg)
	if err == nil {
		_ = client.Close()
		return cfg.Protocol, nil
	}

	// Never silently downgrade FTPS to plaintext FTP.
	if strings.EqualFold(cfg.Protocol, "ftps") {
		return "", fmt.Errorf("FTPS connection failed (plaintext FTP fallback disabled): %w", err)
	}

	// Try fallback protocol
	altProtocol := "sftp"
	altPort := 2022
	if cfg.Protocol == "sftp" {
		altProtocol = "ftp"
		altPort = 21
	}

	altCfg := cfg
	altCfg.Protocol = altProtocol
	altCfg.Port = altPort

	altClient := NewRemoteClient(altProtocol)
	if altErr := altClient.Connect(altCfg); altErr == nil {
		_ = altClient.Close()
		return altProtocol, nil
	}

	// Also check raw TCP ping
	tcpAddr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	conn, tcpErr := net.DialTimeout("tcp", tcpAddr, 4*time.Second)
	if tcpErr != nil {
		return "", fmt.Errorf("host unreachable on %s: %w", tcpAddr, tcpErr)
	}
	conn.Close()

	return "", fmt.Errorf("authentication or protocol handshake failed: %w", err)
}

// isSectionContainer checks if a folder is a repository section/bucket (e.g. public, private, games, etc.)
func isSectionContainer(name string) bool {
	clean := strings.ToLower(strings.TrimSpace(name))
	switch clean {
	case "public", "private", "games", "game", "игры", "releases", "shared", "vip", "torrents",
		"distr", "iso", "content", "repacks", "репаки", "steam", "pc", "pc games", "pc_games",
		"library", "files", "incoming", "downloads", "gog", "portable", "collections", "сборники",
		"rpg", "action", "strategy", "indie", "vr", "novels", "coop", "new", "новинки",
		"2023", "2024", "2025", "2026":
		return true
	default:
		return false
	}
}

const defaultMaxScanDepth = 3

// scanClientRepository scans the repository directory with bounded recursion up to defaultMaxScanDepth.
func scanClientRepository(client RemoteClient, rootPath string, onProgress ScanProgressCallback) ([]RemoteItem, error) {
	return scanClientRepositoryWithDepth(context.Background(), client, rootPath, defaultMaxScanDepth, onProgress)
}

// scanClientRepositoryWithDepth traverses sections and collection folders recursively up to maxDepth.
func scanClientRepositoryWithDepth(ctx context.Context, client RemoteClient, rootPath string, maxDepth int, onProgress ScanProgressCallback) ([]RemoteItem, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if maxDepth < 1 {
		maxDepth = defaultMaxScanDepth
	}

	cleaned := path.Clean(strings.TrimSpace(rootPath))
	if cleaned == "." || cleaned == "/0" || cleaned == "0" || cleaned == "" {
		cleaned = "/"
	}

	seenPaths := make(map[string]bool)
	visitedDirs := make(map[string]bool)
	var allGames []RemoteItem

	addGame := func(item RemoteItem) {
		if item.RemotePath == "" || seenPaths[item.RemotePath] {
			return
		}
		seenPaths[item.RemotePath] = true
		allGames = append(allGames, item)
		if onProgress != nil && len(allGames)%15 == 0 {
			onProgress(len(allGames), item.RemotePath)
		}
	}

	// Probe initial directory (with "/public" fallback on root "/")
	visitedDirs[cleaned] = true
	rootItems, err := client.ListDirectory(cleaned)
	if (err != nil || len(rootItems) == 0) && cleaned == "/" {
		if pubItems, pubErr := client.ListDirectory("/public"); pubErr == nil && len(pubItems) > 0 {
			cleaned = "/public"
			visitedDirs[cleaned] = true
			rootItems = pubItems
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}

	var walk func(items []RemoteItem, breadcrumb string, depth int)
	walk = func(items []RemoteItem, breadcrumb string, depth int) {
		for _, item := range items {
			if ctx.Err() != nil {
				return
			}
			if !item.IsDirectory {
				if breadcrumb != "" && item.ParentPath == "" {
					item.ParentPath = breadcrumb
				}
				addGame(item)
				continue
			}

			isSec := isSectionContainer(item.CleanTitle) || isSectionContainer(item.RawName)
			shouldDescend := depth < maxDepth && (isSec || item.IsCollection)

			if shouldDescend {
				dirClean := path.Clean(item.RemotePath)
				if !visitedDirs[dirClean] {
					visitedDirs[dirClean] = true
					subItems, subErr := client.ListDirectory(item.RemotePath)
					if subErr == nil && len(subItems) > 0 {
						nextCrumb := item.CleanTitle
						if isSec {
							nextCrumb = strings.ToUpper(item.CleanTitle)
						}
						if breadcrumb != "" {
							nextCrumb = breadcrumb + " / " + nextCrumb
						}
						if isSec {
							walk(subItems, nextCrumb, depth+1)
							continue
						}
						// Collection folder: add sub-directories (games inside collection) or fallback to collection itself
						hasSubDirs := false
						for _, sub := range subItems {
							if sub.IsDirectory {
								hasSubDirs = true
								break
							}
						}
						if hasSubDirs {
							walk(subItems, nextCrumb, depth+1)
							continue
						}
					}
				}
			}

			if breadcrumb != "" && item.ParentPath == "" {
				item.ParentPath = breadcrumb
			}
			addGame(item)
		}
	}

	walk(rootItems, "", 0)

	if ctx.Err() != nil {
		return allGames, ctx.Err()
	}

	if onProgress != nil {
		onProgress(len(allGames), cleaned)
	}

	return allGames, nil
}
