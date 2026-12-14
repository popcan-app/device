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
	Path   string `json:"path,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type FileListing struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
	Total   int         `json:"total"`
}

type FilePath struct {
	Path string `json:"path"`
}

type FileMkdir struct {
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

type FileMove struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Overwrite bool   `json:"overwrite,omitempty"`
}

type FileDelete struct {
	Path      string `json:"path"`
	Recursive bool   `json:"recursive,omitempty"`
}

type FileDeleted struct {
	Path    string `json:"path"`
	Deleted int    `json:"deleted"`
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

type AppImagesQuery struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Since   int64  `json:"since,omitempty"`
	Max     int    `json:"max,omitempty"`
}

type AppImage struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
	Probed bool   `json:"probed"`
	Format string `json:"format,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Offset int64  `json:"offset,omitempty"`
}

type AppImages struct {
	Package   string     `json:"package"`
	Images    []AppImage `json:"images"`
	Truncated bool       `json:"truncated"`
}

type AppImageRef struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Path    string `json:"path"`
	Offset  int64  `json:"offset,omitempty"`
}

type AppImageData struct {
	Package string `json:"package"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Data    []byte `json:"data"`
}

func (a API) AppdataImages(ctx context.Context, p AppImagesQuery) (AppImages, error) {
	return callWait[AppImages](ctx, a, "appdata.images", p, 30000)
}

func (a API) AppdataImage(ctx context.Context, p AppImageRef) (AppImageData, error) {
	return callWait[AppImageData](ctx, a, "appdata.image", p, 20000)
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
