package proto

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const (
	maxHeaderLine = 64 << 10
	MaxUploadSize = 4 << 30
	MaxFrameSize  = 16 << 20
)

type sideReply struct {
	OK    bool            `json:"ok"`
	Error json.RawMessage `json:"error"`
}

func DecodeSideReply(line []byte) (json.RawMessage, error) {
	m, err := decodeSide(line)
	return m, err
}

func decodeSide(line []byte) (json.RawMessage, error) {
	var r sideReply
	if err := json.Unmarshal(line, &r); err != nil {
		return nil, ErrProtocol
	}
	if r.OK {
		return json.RawMessage(line), nil
	}
	e := &Error{Code: CodeInternal}
	var obj wireError
	var s string
	switch {
	case json.Unmarshal(r.Error, &obj) == nil && obj.Code != "":
		if validCode(obj.Code) {
			e.Code = obj.Code
		}
		e.Message = truncate(obj.Message, maxMessage)
	case json.Unmarshal(r.Error, &s) == nil:
		e.Code = CodeRejected
		e.Message = truncate(s, maxMessage)
	}
	return nil, e
}

type sideConn struct {
	net.Conn
	r    *bufio.Reader
	stop func() bool
}

func (s *sideConn) Read(p []byte) (int, error) { return s.r.Read(p) }

func (s *sideConn) Close() error {
	s.stop()
	return s.Conn.Close()
}

func openSide(ctx context.Context, d Dialer, socket string, header any, out any) (*sideConn, error) {
	b, err := json.Marshal(header)
	if err != nil {
		return nil, ErrInvalid
	}
	nc, err := d.Dial(ctx, socket)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = nc.Close() })
	if dl, ok := ctx.Deadline(); ok {
		_ = nc.SetDeadline(dl)
	} else {
		_ = nc.SetDeadline(time.Now().Add(DefaultHelloTimeout))
	}
	s := &sideConn{Conn: nc, r: bufio.NewReaderSize(nc, 64<<10), stop: stop}
	if _, err := nc.Write(append(b, '\n')); err != nil {
		err = s.copyErr(ctx, err)
		_ = s.Close()
		return nil, err
	}
	if err := s.readReply(ctx, out); err != nil {
		_ = s.Close()
		return nil, err
	}
	_ = nc.SetDeadline(time.Time{})
	return s, nil
}

func (s *sideConn) readReply(ctx context.Context, out any) error {
	line, err := readLine(s.r, maxHeaderLine)
	if err != nil {
		return sideErr(ctx, err)
	}
	raw, err := decodeSide(line)
	if err != nil {
		return err
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return ErrProtocol
		}
	}
	return nil
}

func (s *sideConn) copyErr(ctx context.Context, err error) error {
	_ = s.Conn.SetReadDeadline(time.Now().Add(time.Second))
	if rerr := s.readReply(ctx, nil); rerr != nil {
		if _, ok := errors.AsType[*Error](rerr); ok {
			return rerr
		}
	}
	return sideErr(ctx, err)
}

func sideErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrTooLarge) {
		return ErrTooLarge
	}
	return ErrClosed
}

type UploadHeader struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size"`
}

type UploadResult struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func ValidUploadID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func (h UploadHeader) Validate() error {
	if !ValidUploadID(h.ID) || h.Size < 1 || h.Size > MaxUploadSize || len(h.Name) > 256 {
		return ErrInvalid
	}
	for _, r := range h.Name {
		if r < 0x20 || r == 0x7f {
			return ErrInvalid
		}
	}
	return nil
}

func Upload(ctx context.Context, d Dialer, h UploadHeader, body io.Reader) (UploadResult, error) {
	if err := h.Validate(); err != nil {
		return UploadResult{}, err
	}
	s, err := openSide(ctx, d, SocketPackages, h, nil)
	if err != nil {
		return UploadResult{}, err
	}
	defer s.Close()
	sum := sha256.New()
	if _, err := io.CopyN(s.Conn, io.TeeReader(body, sum), h.Size); err != nil {
		return UploadResult{}, s.copyErr(ctx, err)
	}
	var r UploadResult
	if err := s.readReply(ctx, &r); err != nil {
		return UploadResult{}, err
	}
	if r.Size != h.Size || r.ID != h.ID || r.SHA256 != hex.EncodeToString(sum.Sum(nil)) {
		return r, ErrProtocol
	}
	return r, nil
}

type ScreenRequest struct {
	Display        int    `json:"display"`
	MaxSize        int    `json:"maxSize,omitempty"`
	BitRate        int    `json:"bitRate,omitempty"`
	MaxFps         int    `json:"maxFps,omitempty"`
	IFrameInterval int    `json:"iFrameInterval,omitempty"`
	Codec          string `json:"codec,omitempty"`
	Framing        string `json:"framing,omitempty"`
}

const FramingLength = "length"

type ScreenHeader struct {
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Codec   string `json:"codec"`
	Format  string `json:"format"`
	Display int    `json:"display"`
	Framing string `json:"framing,omitempty"`
}

type ScreenStream struct {
	Header ScreenHeader
	s      *sideConn
	wmu    sync.Mutex
}

func OpenScreen(ctx context.Context, d Dialer, req ScreenRequest) (*ScreenStream, error) {
	var h ScreenHeader
	s, err := openSide(ctx, d, SocketScreen, req, &h)
	if err != nil {
		return nil, err
	}
	if h.Framing != req.Framing || h.Width <= 0 || h.Height <= 0 || h.Width > 16384 || h.Height > 16384 {
		_ = s.Close()
		return nil, ErrProtocol
	}
	return &ScreenStream{Header: h, s: s}, nil
}

func (st *ScreenStream) Read(p []byte) (int, error) { return st.s.Read(p) }

// Frame reads one buffer of the encoder from a stream asked for with FramingLength.
func (st *ScreenStream) Frame() ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(st.s, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n == 0 || n > MaxFrameSize {
		return nil, ErrProtocol
	}
	b := make([]byte, n)
	_, err := io.ReadFull(st.s, b)
	return b, err
}

func (st *ScreenStream) Keyframe() error { return st.ask(`{"keyframe":true}`) }

func (st *ScreenStream) BitRate(bits int) error { return st.ask(fmt.Sprintf(`{"bitRate":%d}`, bits)) }

func (st *ScreenStream) ask(line string) error {
	st.wmu.Lock()
	defer st.wmu.Unlock()
	_, err := st.s.Conn.Write([]byte(line + "\n"))
	return err
}

func (st *ScreenStream) Close() error { return st.s.Close() }

type FileRead struct {
	User   int    `json:"user,omitempty"`
	Path   string `json:"path"`
	Offset int64  `json:"offset,omitempty"`
	Size   *int64 `json:"size,omitempty"`
}

type FileReadHeader struct {
	Size   int64 `json:"size"`
	Total  int64 `json:"total"`
	Offset int64 `json:"offset"`
}

type FileReader struct {
	Header FileReadHeader
	r      io.Reader
	s      *sideConn
}

func (f *FileReader) Read(p []byte) (int, error) { return f.r.Read(p) }

func (f *FileReader) Close() error { return f.s.Close() }

func ReadFile(ctx context.Context, d Dialer, req FileRead) (*FileReader, error) {
	var h FileReadHeader
	s, err := openSide(ctx, d, SocketFiles, struct {
		Op string `json:"op"`
		FileRead
	}{"read", req}, &h)
	if err != nil {
		return nil, err
	}
	if h.Size < 0 {
		_ = s.Close()
		return nil, ErrProtocol
	}
	return &FileReader{Header: h, r: &exactReader{r: s, n: h.Size}, s: s}, nil
}

type exactReader struct {
	r io.Reader
	n int64
}

func (e *exactReader) Read(p []byte) (int, error) {
	if e.n <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > e.n {
		p = p[:e.n]
	}
	n, err := e.r.Read(p)
	e.n -= int64(n)
	if err == io.EOF && e.n > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

type FileWrite struct {
	User   int    `json:"user,omitempty"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Offset *int64 `json:"offset,omitempty"`
	Mkdirs *bool  `json:"mkdirs,omitempty"`
	// Expect replaces the file only while it is still the one FilesStat described; otherwise the write is CodeConflict.
	Expect *FileExpect `json:"expect,omitempty"`
}

type FileExpect struct {
	Size  int64 `json:"size"`
	Mtime int64 `json:"mtime"`
}

type FileWritten struct {
	User   int    `json:"user,omitempty"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Total  int64  `json:"total"`
	SHA256 string `json:"sha256"`
}

func WriteFile(ctx context.Context, d Dialer, req FileWrite, body io.Reader) (FileWritten, error) {
	if req.Size < 0 {
		return FileWritten{}, ErrInvalid
	}
	s, err := openSide(ctx, d, SocketFiles, struct {
		Op string `json:"op"`
		FileWrite
	}{"write", req}, nil)
	if err != nil {
		return FileWritten{}, err
	}
	defer s.Close()
	sum := sha256.New()
	if _, err := io.CopyN(s.Conn, io.TeeReader(body, sum), req.Size); err != nil {
		return FileWritten{}, s.copyErr(ctx, err)
	}
	var w FileWritten
	if err := s.readReply(ctx, &w); err != nil {
		return FileWritten{}, err
	}
	if w.Size != req.Size || w.SHA256 != hex.EncodeToString(sum.Sum(nil)) {
		return w, ErrProtocol
	}
	return w, nil
}

type LogFollow struct {
	LogFilter
	Tail int `json:"tail,omitempty"`
}

type LogStream struct {
	s   *sideConn
	max int
}

func FollowLogs(ctx context.Context, d Dialer, req LogFollow) (*LogStream, error) {
	s, err := openSide(ctx, d, SocketLogs, req, nil)
	if err != nil {
		return nil, err
	}
	return &LogStream{s: s, max: 1 << 20}, nil
}

func (l *LogStream) Next() (LogEntry, error) {
	line, err := readLine(l.s.r, l.max)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return LogEntry{}, ErrTooLarge
		}
		return LogEntry{}, ErrClosed
	}
	var e LogEntry
	if err := json.Unmarshal(line, &e); err != nil {
		return LogEntry{}, ErrProtocol
	}
	return e, nil
}

func (l *LogStream) Close() error { return l.s.Close() }

const (
	PartData     = "data"
	PartUserDE   = "user_de"
	PartExternal = "external"
	PartObb      = "obb"
	PartKeystore = "keystore"
)

type AppDataExport struct {
	Package string   `json:"package"`
	User    int      `json:"user,omitempty"`
	Parts   []string `json:"parts,omitempty"`
	Cache   bool     `json:"cache,omitempty"`
}

func ExportAppData(ctx context.Context, d Dialer, req AppDataExport) (io.ReadCloser, error) {
	return openSide(ctx, d, SocketAppData, struct {
		Op string `json:"op"`
		AppDataExport
	}{"export", req}, nil)
}

type AppDataImport struct {
	Package string   `json:"package"`
	User    int      `json:"user,omitempty"`
	Size    int64    `json:"size"`
	Parts   []string `json:"parts,omitempty"`
}

type AppDataImported struct {
	Entries int   `json:"entries"`
	Bytes   int64 `json:"bytes"`
	Skipped int   `json:"skipped"`
}

func ImportAppData(ctx context.Context, d Dialer, req AppDataImport, tar io.Reader) (AppDataImported, error) {
	if req.Size < 0 {
		return AppDataImported{}, ErrInvalid
	}
	s, err := openSide(ctx, d, SocketAppData, struct {
		Op string `json:"op"`
		AppDataImport
	}{"import", req}, nil)
	if err != nil {
		return AppDataImported{}, err
	}
	defer s.Close()
	if _, err := io.CopyN(s.Conn, tar, req.Size); err != nil {
		return AppDataImported{}, s.copyErr(ctx, err)
	}
	var r AppDataImported
	err = s.readReply(ctx, &r)
	return r, err
}

type AppFileRead struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Part    string `json:"part,omitempty"`
	Path    string `json:"path"`
	Offset  int64  `json:"offset,omitempty"`
	Size    *int64 `json:"size,omitempty"`
}

type AppFileReadHeader struct {
	Part   string `json:"part"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Total  int64  `json:"total"`
	Offset int64  `json:"offset"`
}

type AppFileReader struct {
	Header AppFileReadHeader
	r      io.Reader
	s      *sideConn
}

func (f *AppFileReader) Read(p []byte) (int, error) { return f.r.Read(p) }

func (f *AppFileReader) Close() error { return f.s.Close() }

func ReadAppFile(ctx context.Context, d Dialer, req AppFileRead) (*AppFileReader, error) {
	var h AppFileReadHeader
	s, err := openSide(ctx, d, SocketAppData, struct {
		Op string `json:"op"`
		AppFileRead
	}{"read", req}, &h)
	if err != nil {
		return nil, err
	}
	if h.Size < 0 {
		_ = s.Close()
		return nil, ErrProtocol
	}
	return &AppFileReader{Header: h, r: &exactReader{r: s, n: h.Size}, s: s}, nil
}

type AppFileWrite struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Part    string `json:"part,omitempty"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Offset  *int64 `json:"offset,omitempty"`
	Mkdirs  *bool  `json:"mkdirs,omitempty"`
}

type AppFileWritten struct {
	Part   string `json:"part"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Total  int64  `json:"total"`
	SHA256 string `json:"sha256"`
}

func WriteAppFile(ctx context.Context, d Dialer, req AppFileWrite, body io.Reader) (AppFileWritten, error) {
	if req.Size < 0 {
		return AppFileWritten{}, ErrInvalid
	}
	s, err := openSide(ctx, d, SocketAppData, struct {
		Op string `json:"op"`
		AppFileWrite
	}{"write", req}, nil)
	if err != nil {
		return AppFileWritten{}, err
	}
	defer s.Close()
	if _, err := io.CopyN(s.Conn, body, req.Size); err != nil {
		return AppFileWritten{}, s.copyErr(ctx, err)
	}
	var r AppFileWritten
	err = s.readReply(ctx, &r)
	return r, err
}

type CameraFeed struct {
	Camera string `json:"camera,omitempty"`
	Format string `json:"format"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

type CameraFeedWriter struct {
	s *sideConn
}

func OpenCameraFeed(ctx context.Context, d Dialer, req CameraFeed) (*CameraFeedWriter, error) {
	s, err := openSide(ctx, d, SocketCameraFeed, req, nil)
	if err != nil {
		return nil, err
	}
	return &CameraFeedWriter{s: s}, nil
}

func (c *CameraFeedWriter) WriteFrame(frame []byte) error {
	if len(frame) > MaxFrameSize {
		return ErrInvalid
	}
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(frame)))
	if _, err := c.s.Conn.Write(n[:]); err != nil {
		return ErrClosed
	}
	if _, err := c.s.Conn.Write(frame); err != nil {
		return ErrClosed
	}
	return nil
}

func (c *CameraFeedWriter) Close() error { return c.s.Close() }

type MicrophoneFormat struct {
	Format   string `json:"format"`
	Rate     int    `json:"rate"`
	Channels int    `json:"channels"`
}

func OpenMicrophone(ctx context.Context, d Dialer, req MicrophoneFormat) (io.WriteCloser, error) {
	if req.Format == "" {
		req.Format = "s16le"
	}
	if req.Rate == 0 {
		req.Rate = 48000
	}
	if req.Channels == 0 {
		req.Channels = 1
	}
	return openSide(ctx, d, SocketMicrophone, req, nil)
}

func (c *Client) Upload(ctx context.Context, h UploadHeader, body io.Reader) (UploadResult, error) {
	return Upload(ctx, c.d, h, body)
}

func (c *Client) OpenScreen(ctx context.Context, req ScreenRequest) (*ScreenStream, error) {
	return OpenScreen(ctx, c.d, req)
}

func (c *Client) ReadFile(ctx context.Context, req FileRead) (*FileReader, error) {
	return ReadFile(ctx, c.d, req)
}

func (c *Client) WriteFile(ctx context.Context, req FileWrite, body io.Reader) (FileWritten, error) {
	return WriteFile(ctx, c.d, req, body)
}

func (c *Client) FollowLogs(ctx context.Context, req LogFollow) (*LogStream, error) {
	return FollowLogs(ctx, c.d, req)
}

func (c *Client) ExportAppData(ctx context.Context, req AppDataExport) (io.ReadCloser, error) {
	return ExportAppData(ctx, c.d, req)
}

func (c *Client) ImportAppData(ctx context.Context, req AppDataImport, tar io.Reader) (AppDataImported, error) {
	return ImportAppData(ctx, c.d, req, tar)
}

func (c *Client) ReadAppFile(ctx context.Context, req AppFileRead) (*AppFileReader, error) {
	return ReadAppFile(ctx, c.d, req)
}

func (c *Client) WriteAppFile(ctx context.Context, req AppFileWrite, body io.Reader) (AppFileWritten, error) {
	return WriteAppFile(ctx, c.d, req, body)
}

func (c *Client) OpenCameraFeed(ctx context.Context, req CameraFeed) (*CameraFeedWriter, error) {
	return OpenCameraFeed(ctx, c.d, req)
}

func (c *Client) OpenMicrophone(ctx context.Context, req MicrophoneFormat) (io.WriteCloser, error) {
	return OpenMicrophone(ctx, c.d, req)
}

const (
	AudioOpus = "opus"
	AudioPCM  = "pcm"
)

type AudioRequest struct {
	Format     string `json:"format"`
	SampleRate int    `json:"sampleRate,omitempty"`
	Channels   int    `json:"channels,omitempty"`
	Bitrate    int    `json:"bitrate,omitempty"`
}

type AudioHeader struct {
	Format     string `json:"format"`
	Encoding   string `json:"encoding,omitempty"`
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
	Bitrate    int    `json:"bitrate,omitempty"`
	Framing    string `json:"framing,omitempty"`
	PreSkip    int    `json:"preSkip,omitempty"`
	OpusHead   []byte `json:"opusHead,omitempty"`
}

type AudioPacket struct {
	PTS  time.Duration
	Data []byte
}

const MaxAudioPacket = 64 << 10

type AudioStream struct {
	Header AudioHeader
	s      *sideConn
}

func OpenAudio(ctx context.Context, d Dialer, req AudioRequest) (*AudioStream, error) {
	if req.Format != AudioOpus && req.Format != AudioPCM {
		return nil, ErrInvalid
	}
	var h AudioHeader
	s, err := openSide(ctx, d, SocketAudio, req, &h)
	if err != nil {
		return nil, err
	}
	bad := h.Format != req.Format || h.SampleRate <= 0 || h.SampleRate > 48000 || h.Channels < 1 || h.Channels > 2
	if h.Format == AudioOpus && (h.Framing != "length-pts" || len(h.OpusHead) < 19) {
		bad = true
	}
	if bad {
		_ = s.Close()
		return nil, ErrProtocol
	}
	return &AudioStream{Header: h, s: s}, nil
}

func (a *AudioStream) Read(p []byte) (int, error) {
	if a.Header.Format != AudioPCM {
		return 0, ErrInvalid
	}
	return a.s.Read(p)
}

func (a *AudioStream) NextPacket() (AudioPacket, error) {
	if a.Header.Format != AudioOpus {
		return AudioPacket{}, ErrInvalid
	}
	var hdr [12]byte
	if _, err := io.ReadFull(a.s, hdr[:]); err != nil {
		return AudioPacket{}, ErrClosed
	}
	n := binary.BigEndian.Uint32(hdr[:4])
	if n == 0 || n > MaxAudioPacket {
		return AudioPacket{}, ErrProtocol
	}
	p := AudioPacket{PTS: time.Duration(int64(binary.BigEndian.Uint64(hdr[4:]))) * time.Microsecond, Data: make([]byte, n)}
	if _, err := io.ReadFull(a.s, p.Data); err != nil {
		return AudioPacket{}, ErrClosed
	}
	return p, nil
}

func (a *AudioStream) Close() error { return a.s.Close() }

func (c *Client) OpenAudio(ctx context.Context, req AudioRequest) (*AudioStream, error) {
	return OpenAudio(ctx, c.d, req)
}
