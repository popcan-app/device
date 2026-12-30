package proto

import (
	"context"
	"encoding/json"
)

type FileEntry struct {
	Name  string `json:"name,omitempty"`
	Path  string `json:"path,omitempty"`
	Type  string `json:"type"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

type FilesList struct {
	User   int    `json:"user,omitempty"`
	Path   string `json:"path,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type FileListing struct {
	User    int         `json:"user,omitempty"`
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
	Total   int         `json:"total"`
}

type FilePath struct {
	User int    `json:"user,omitempty"`
	Path string `json:"path"`
}

type FileMkdir struct {
	User    int    `json:"user,omitempty"`
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

type FileMove struct {
	User      int    `json:"user,omitempty"`
	From      string `json:"from"`
	To        string `json:"to"`
	Overwrite bool   `json:"overwrite,omitempty"`
}

type FileDelete struct {
	User      int    `json:"user,omitempty"`
	Path      string `json:"path"`
	Recursive bool   `json:"recursive,omitempty"`
}

type FileDeleted struct {
	User    int    `json:"user,omitempty"`
	Path    string `json:"path"`
	Deleted int    `json:"deleted"`
}

const (
	SavedPrint    = "print"
	SavedDownload = "download"
	SavedByApp    = "saved"

	MaxFilesSaved  = 50
	MaxFilesRecent = 500
)

// SavedFile is a file that became whole on the shared storage. Path is as in FilesList of User; it, Type and the bytes come from strangers.
type SavedFile struct {
	ID      int64  `json:"id"`
	User    int    `json:"user,omitempty"`
	Package string `json:"package,omitempty"`
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Type    string `json:"type,omitempty"`
	Size    int64  `json:"size"`
	Time    int64  `json:"time"`
	// Own says that the client wrote the file itself with WriteFile.
	Own bool `json:"own,omitempty"`
}

// FilesSaved holds the oldest files not yet announced, at most MaxFilesSaved; with More the rest is read with FilesRecent after the last one.
type FilesSaved struct {
	Files []SavedFile `json:"files"`
	Last  int64       `json:"last"`
	More  bool        `json:"more,omitempty"`
}

type FilesRecentQuery struct {
	After int64 `json:"after,omitempty"`
	Since int64 `json:"since,omitempty"`
	Limit int   `json:"limit,omitempty"`
}

// FilesRecent is oldest first. Last is the newest id the phone has given; one below the caller's After means that the phone was reset.
type FilesRecent struct {
	Files []SavedFile `json:"files"`
	Last  int64       `json:"last"`
	More  bool        `json:"more,omitempty"`
}

func (a API) FilesList(ctx context.Context, p FilesList) (FileListing, error) {
	return call[FileListing](ctx, a, "files.list", p)
}

func (a API) FilesStat(ctx context.Context, p FilePath) (FileEntry, error) {
	return call[FileEntry](ctx, a, "files.stat", p)
}

func (a API) FilesMkdir(ctx context.Context, p FilePath) (FileMkdir, error) {
	return call[FileMkdir](ctx, a, "files.mkdir", p)
}

func (a API) FilesMove(ctx context.Context, p FileMove) (FileMove, error) {
	return call[FileMove](ctx, a, "files.move", p)
}

func (a API) FilesDelete(ctx context.Context, p FileDelete) (FileDeleted, error) {
	return callWait[FileDeleted](ctx, a, "files.delete", p, 120000)
}

func (a API) FilesRecent(ctx context.Context, p FilesRecentQuery) (FilesRecent, error) {
	return call[FilesRecent](ctx, a, "files.recent", p)
}

type LogFilter struct {
	Package string   `json:"package,omitempty"`
	UID     *int     `json:"uid,omitempty"`
	PID     int      `json:"pid,omitempty"`
	Since   int64    `json:"since,omitempty"`
	Max     int      `json:"max,omitempty"`
	Level   string   `json:"level,omitempty"`
	Tag     string   `json:"tag,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Buffers []string `json:"buffers,omitempty"`
}

type LogEntry struct {
	Time    int64  `json:"time"`
	PID     int    `json:"pid"`
	TID     int    `json:"tid"`
	UID     int    `json:"uid"`
	Level   string `json:"level"`
	Tag     string `json:"tag"`
	Message string `json:"message"`
	Buffer  string `json:"buffer"`
}

type LogEntries struct {
	Entries   []LogEntry `json:"entries"`
	Truncated bool       `json:"truncated"`
}

func (a API) LogsRead(ctx context.Context, p LogFilter) (LogEntries, error) {
	return callWait[LogEntries](ctx, a, "logs.read", p, 30000)
}

type AppDatabase struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	WAL   bool   `json:"wal"`
}

type AppDatabases struct {
	Package   string        `json:"package"`
	Databases []AppDatabase `json:"databases"`
}

type AppDataQuery struct {
	Package   string `json:"package"`
	User      int    `json:"user,omitempty"`
	DB        string `json:"db"`
	SQL       string `json:"sql"`
	ReadOnly  *bool  `json:"readOnly,omitempty"`
	MaxRows   int    `json:"maxRows,omitempty"`
	MaxBytes  int    `json:"maxBytes,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type QueryResult struct {
	Columns   []string            `json:"columns"`
	Rows      [][]json.RawMessage `json:"rows"`
	Truncated bool                `json:"truncated"`
	Immutable bool                `json:"immutable,omitempty"`
}

func (a API) AppdataDatabases(ctx context.Context, p PackageRef) (AppDatabases, error) {
	return callWait[AppDatabases](ctx, a, "appdata.databases", p, 15000)
}

func (a API) AppdataQuery(ctx context.Context, p AppDataQuery) (QueryResult, error) {
	return callWait[QueryResult](ctx, a, "appdata.query", p, timeoutOr(p.TimeoutMs, 5000))
}

type AppFileList struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Part    string `json:"part,omitempty"`
	Path    string `json:"path,omitempty"`
	Offset  int    `json:"offset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

type AppFileListing struct {
	Package string      `json:"package"`
	User    int         `json:"user,omitempty"`
	Part    string      `json:"part"`
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
	Total   int         `json:"total"`
}

type AppFilePath struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Part    string `json:"part,omitempty"`
	Path    string `json:"path"`
}

type AppFileStat struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Part    string `json:"part"`
	Path    string `json:"path"`
	Type    string `json:"type"`
	Size    int64  `json:"size"`
	Mtime   int64  `json:"mtime"`
}

type AppFileMkdir struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Part    string `json:"part"`
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

type AppFileMove struct {
	Package   string `json:"package"`
	User      int    `json:"user,omitempty"`
	Part      string `json:"part,omitempty"`
	From      string `json:"from"`
	To        string `json:"to"`
	Overwrite bool   `json:"overwrite,omitempty"`
}

type AppFileMoved struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Part    string `json:"part"`
	From    string `json:"from"`
	To      string `json:"to"`
}

type AppFileDelete struct {
	Package   string `json:"package"`
	User      int    `json:"user,omitempty"`
	Part      string `json:"part,omitempty"`
	Path      string `json:"path"`
	Recursive bool   `json:"recursive,omitempty"`
}

type AppFileDeleted struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Part    string `json:"part"`
	Path    string `json:"path"`
	Deleted int    `json:"deleted"`
}

func (a API) AppdataList(ctx context.Context, p AppFileList) (AppFileListing, error) {
	return callWait[AppFileListing](ctx, a, "appdata.list", p, 20000)
}

func (a API) AppdataStat(ctx context.Context, p AppFilePath) (AppFileStat, error) {
	return callWait[AppFileStat](ctx, a, "appdata.stat", p, 20000)
}

func (a API) AppdataMkdir(ctx context.Context, p AppFilePath) (AppFileMkdir, error) {
	return callWait[AppFileMkdir](ctx, a, "appdata.mkdir", p, 20000)
}

func (a API) AppdataMove(ctx context.Context, p AppFileMove) (AppFileMoved, error) {
	return callWait[AppFileMoved](ctx, a, "appdata.move", p, 35000)
}

func (a API) AppdataDelete(ctx context.Context, p AppFileDelete) (AppFileDeleted, error) {
	return callWait[AppFileDeleted](ctx, a, "appdata.delete", p, 120000)
}

type AppDataAudit struct {
	Op      string   `json:"op"`
	Package string   `json:"package,omitempty"`
	User    int      `json:"user,omitempty"`
	Part    string   `json:"part,omitempty"`
	OK      bool     `json:"ok"`
	Code    string   `json:"code,omitempty"`
	Ms      int64    `json:"ms"`
	DB      string   `json:"db,omitempty"`
	SQL     string   `json:"sql,omitempty"`
	Rows    int      `json:"rows,omitempty"`
	Parts   []string `json:"parts,omitempty"`
	Bytes   int64    `json:"bytes,omitempty"`
	Entries int      `json:"entries,omitempty"`
	Path    string   `json:"path,omitempty"`
	PeerUID *int     `json:"peerUid,omitempty"`
}
