package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf16"

	_ "modernc.org/sqlite"
)

// Types

type DbInfo struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Exists bool   `json:"exists"`
}

type Overview struct {
	DbSize       int64  `json:"db_size"`
	TotalClips   int    `json:"total_clips"`
	TotalData    int    `json:"total_data_rows"`
	DateMin      string `json:"date_min"`
	DateMax      string `json:"date_max"`
}

type FormatStat struct {
	Fmt        string `json:"fmt"`
	ClipCount  int    `json:"clip_count"`
	DataCount  int    `json:"data_count"`
	TotalBytes int64  `json:"total_bytes"`
}

type ClipItem struct {
	ClipID    int    `json:"clip_id"`
	Formats   string `json:"formats"`
	TotalSize int64  `json:"total_size"`
	Preview   string `json:"preview"`
	ClipDate  string `json:"clip_date"`
}

type ClipsPage struct {
	Clips []ClipItem `json:"clips"`
	Total int        `json:"total"`
	Page  int        `json:"page"`
	Size  int        `json:"size"`
	Pages int        `json:"pages"`
}

type ClipEntry struct {
	DataID int    `json:"data_id"`
	Fmt    string `json:"fmt"`
	Size   int64  `json:"size"`
}

type ClipDetail struct {
	ClipID   int         `json:"clip_id"`
	Text     string      `json:"text"`
	ClipDate string      `json:"clip_date"`
	Entries  []ClipEntry `json:"entries"`
}

type CleanupRule struct {
	Format     string `json:"format"`
	KeepMonths int    `json:"keep_months"`
	MinSizeKB  int    `json:"min_size_kb"` // only delete clips larger than this (0 = no size filter)
}

type CleanupRequest struct {
	Rules      []CleanupRule `json:"rules"`
	ExtraIDs   []int         `json:"extra_ids"`
	ExportPath string        `json:"export_path"`
}

type EstimateDetail struct {
	Format     string `json:"format"`
	KeepMonths int    `json:"keep_months,omitempty"`
	Clips      int    `json:"clips"`
	Bytes      int64  `json:"bytes"`
}

type EstimateResult struct {
	TotalBytes int64            `json:"total_bytes"`
	TotalClips int              `json:"total_clips"`
	Details    []EstimateDetail `json:"details"`
}

type CleanupResult struct {
	DeletedClips  int    `json:"deleted_clips"`
	DeletedData   int    `json:"deleted_data_rows"`
	BackupPath    string `json:"backup_path"`
	DbSizeAfter   int64  `json:"db_size_after"`
	ExportedCount int    `json:"exported_count"`
	DeletedIDs    []int  `json:"-"` // internal use, not sent to frontend
}

// Clipboard format constants
const (
	FmtUnicodeText = "CF_UNICODETEXT"
	FmtText        = "CF_TEXT"
	FmtHTML        = "HTML Format"
	FmtRTF         = "Rich Text Format"
	FmtDIB         = "CF_DIB"
	FmtHDROP       = "CF_HDROP"
)

// Format-to-extension mapping
var formatExtMap = map[string]struct{ Ext, Mime string }{
	FmtDIB:         {".png", "image/png"},
	FmtUnicodeText: {".txt", "text/plain"},
	FmtText:        {".txt", "text/plain"},
	FmtHTML:        {".html", "text/html"},
	FmtRTF:         {".rtf", "application/rtf"},
	FmtHDROP:       {".txt", "text/plain"},
}

func ExtForFormat(format string) string {
	if info, ok := formatExtMap[format]; ok {
		return info.Ext
	}
	return ".bin"
}

// DB

type DB struct {
	dbPath     string
	analysisDB string
	aDB        *sql.DB // persistent analysis connection
}

func NewDB(dbPath string) *DB {
	tmpDir := os.TempDir()
	return &DB{
		dbPath:     dbPath,
		analysisDB: filepath.Join(tmpDir, "Ditto_analysis.db"),
	}
}

func (d *DB) CopyForAnalysis() error {
	d.closeAnalysis()

	if err := copyFile(d.dbPath, d.analysisDB); err != nil {
		return fmt.Errorf("copy db: %w", err)
	}

	db, err := sql.Open("sqlite", d.analysisDB)
	if err != nil {
		return err
	}

	_, _ = db.Exec("DROP TABLE IF EXISTS DataSize")
	_, err = db.Exec(`CREATE TABLE DataSize AS
		SELECT lID, lParentID, strClipBoardFormat, LENGTH(ooData) AS data_size FROM Data`)
	if err != nil {
		db.Close()
		return fmt.Errorf("build size index: %w", err)
	}
	_, _ = db.Exec("CREATE INDEX idx_ds_parent ON DataSize(lParentID)")
	_, _ = db.Exec("CREATE INDEX idx_ds_format ON DataSize(strClipBoardFormat)")

	d.aDB = db
	return nil
}

// RefreshAnalysis incrementally updates the analysis DB after a cleanup,
// avoiding a full re-copy of the multi-GB database.
func (d *DB) RefreshAnalysis(deletedIDs []int) error {
	db, err := d.analysis()
	if err != nil {
		return err
	}
	for i := 0; i < len(deletedIDs); i += 500 {
		end := min(i+500, len(deletedIDs))
		batch := deletedIDs[i:end]
		ph := makePlaceholders(len(batch))
		args := intsToArgs(batch)
		_, _ = db.Exec(fmt.Sprintf("DELETE FROM DataSize WHERE lParentID IN (%s)", ph), args...)
		_, _ = db.Exec(fmt.Sprintf("DELETE FROM Data WHERE lParentID IN (%s)", ph), args...)
		_, _ = db.Exec(fmt.Sprintf("DELETE FROM Main WHERE lID IN (%s)", ph), args...)
	}
	return nil
}

func (d *DB) closeAnalysis() {
	if d.aDB != nil {
		d.aDB.Close()
		d.aDB = nil
	}
}

func (d *DB) analysis() (*sql.DB, error) {
	if d.aDB == nil {
		return nil, fmt.Errorf("analysis database not initialized")
	}
	return d.aDB, nil
}

func (d *DB) openLive() (*sql.DB, error) {
	return sql.Open("sqlite", d.dbPath)
}

func (d *DB) dbSize() int64 {
	info, err := os.Stat(d.dbPath)
	if err != nil {
		return 0
	}
	return info.Size()
}

func isDittoRunning() bool {
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq Ditto.exe", "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "Ditto.exe")
}

// Queries

func (d *DB) GetOverview() (*Overview, error) {
	db, err := d.analysis()
	if err != nil {
		return nil, err
	}

	o := &Overview{DbSize: d.dbSize()}
	_ = db.QueryRow("SELECT COUNT(*) FROM Main").Scan(&o.TotalClips)
	_ = db.QueryRow("SELECT COUNT(*) FROM DataSize").Scan(&o.TotalData)
	_ = db.QueryRow(`SELECT datetime(MIN(lDate),'unixepoch','localtime'), datetime(MAX(lDate),'unixepoch','localtime') FROM Main`).
		Scan(&o.DateMin, &o.DateMax)
	return o, nil
}

func (d *DB) GetFormatStats() ([]FormatStat, error) {
	db, err := d.analysis()
	if err != nil {
		return nil, err
	}

	rows, err := db.Query(`SELECT strClipBoardFormat, COUNT(DISTINCT lParentID), COUNT(*), SUM(data_size)
		FROM DataSize GROUP BY strClipBoardFormat ORDER BY SUM(data_size) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stats []FormatStat
	for rows.Next() {
		var s FormatStat
		if err := rows.Scan(&s.Fmt, &s.ClipCount, &s.DataCount, &s.TotalBytes); err != nil {
			continue
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

func (d *DB) GetClipsPage(page, size int, format, search string) (*ClipsPage, error) {
	db, err := d.analysis()
	if err != nil {
		return nil, err
	}

	offset := (page - 1) * size
	var conditions []string
	var args []interface{}
	if format != "" {
		conditions = append(conditions, "ds.strClipBoardFormat = ?")
		args = append(args, format)
	}
	if search != "" {
		conditions = append(conditions, "m.mText LIKE ?")
		args = append(args, "%"+search+"%")
	}
	where := ""
	if len(conditions) > 0 {
		where = "WHERE " + strings.Join(conditions, " AND ")
	}

	var total int
	_ = db.QueryRow(fmt.Sprintf("SELECT COUNT(DISTINCT ds.lParentID) FROM DataSize ds LEFT JOIN Main m ON ds.lParentID=m.lID %s", where), args...).Scan(&total)

	query := fmt.Sprintf(`SELECT ds.lParentID, GROUP_CONCAT(DISTINCT ds.strClipBoardFormat), SUM(ds.data_size),
		m.mText, datetime(m.lDate,'unixepoch','localtime')
		FROM DataSize ds LEFT JOIN Main m ON ds.lParentID=m.lID %s
		GROUP BY ds.lParentID ORDER BY SUM(ds.data_size) DESC LIMIT ? OFFSET ?`, where)
	rows, err := db.Query(query, append(args, size, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	clips := []ClipItem{}
	for rows.Next() {
		var c ClipItem
		var text sql.NullString
		var date sql.NullString
		if err := rows.Scan(&c.ClipID, &c.Formats, &c.TotalSize, &text, &date); err != nil {
			continue
		}
		if text.Valid {
			c.Preview = text.String
			if len(c.Preview) > 200 {
				c.Preview = c.Preview[:200]
			}
		}
		if date.Valid {
			c.ClipDate = date.String
		}
		clips = append(clips, c)
	}

	pages := (total + size - 1) / size
	if pages < 1 {
		pages = 1
	}
	return &ClipsPage{Clips: clips, Total: total, Page: page, Size: size, Pages: pages}, nil
}

func (d *DB) GetClipDetail(clipId int) (*ClipDetail, error) {
	db, err := d.analysis()
	if err != nil {
		return nil, err
	}

	detail := &ClipDetail{ClipID: clipId, Entries: []ClipEntry{}}
	var text sql.NullString
	var date sql.NullString
	_ = db.QueryRow("SELECT mText, datetime(lDate,'unixepoch','localtime') FROM Main WHERE lID=?", clipId).
		Scan(&text, &date)
	if text.Valid {
		detail.Text = text.String
	}
	if date.Valid {
		detail.ClipDate = date.String
	}

	rows, err := db.Query("SELECT lID, strClipBoardFormat, data_size FROM DataSize WHERE lParentID=? ORDER BY data_size DESC", clipId)
	if err != nil {
		return detail, nil
	}
	defer rows.Close()

	for rows.Next() {
		var e ClipEntry
		if err := rows.Scan(&e.DataID, &e.Fmt, &e.Size); err != nil {
			continue
		}
		detail.Entries = append(detail.Entries, e)
	}
	return detail, nil
}

func (d *DB) fetchClipBlob(clipId int, format string) ([]byte, error) {
	db, err := d.analysis()
	if err != nil {
		return nil, err
	}
	var data []byte
	err = db.QueryRow("SELECT ooData FROM Data WHERE lParentID=? AND strClipBoardFormat=? LIMIT 1",
		clipId, format).Scan(&data)
	if err != nil {
		return nil, fmt.Errorf("data not found")
	}
	return data, nil
}

// decodeClipText converts raw clipboard data to readable text.
func decodeClipText(data []byte, format string) string {
	switch format {
	case FmtUnicodeText:
		return decodeUTF16LE(data)
	case FmtText:
		return strings.TrimRight(string(data), "\x00")
	case FmtHTML:
		text := string(data)
		start := strings.Index(text, "<!--StartFragment-->")
		end := strings.Index(text, "<!--EndFragment-->")
		if start >= 0 && end >= 0 {
			return text[start : end+len("<!--EndFragment-->")]
		}
		return text
	case FmtRTF:
		return string(data)
	case FmtHDROP:
		return decodeHDROP(data)
	default:
		return fmt.Sprintf("(binary %d bytes)", len(data))
	}
}

func (d *DB) GetClipPreview(clipId int, format string) (string, error) {
	data, err := d.fetchClipBlob(clipId, format)
	if err != nil {
		return "", err
	}

	if format == FmtDIB {
		pngData, err := dibToPNG(data)
		if err != nil {
			return "", err
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngData), nil
	}

	text := decodeClipText(data, format)
	if len(text) > 50000 {
		text = text[:50000] + "\n... (truncated)"
	}
	return text, nil
}

func (d *DB) GetClipRawForDownload(clipId int, format string) ([]byte, error) {
	data, err := d.fetchClipBlob(clipId, format)
	if err != nil {
		return nil, err
	}

	switch format {
	case FmtDIB:
		pngData, err := dibToPNG(data)
		if err != nil {
			return dibToBMP(data), nil
		}
		return pngData, nil
	case FmtUnicodeText, FmtText, FmtHDROP:
		return []byte(decodeClipText(data, format)), nil
	default:
		return data, nil
	}
}

// Cleanup operations

func (d *DB) EstimateCleanup(req CleanupRequest) (*EstimateResult, error) {
	db, err := d.analysis()
	if err != nil {
		return nil, err
	}

	result := &EstimateResult{}
	result.Details = []EstimateDetail{}

	for _, rule := range req.Rules {
		if rule.KeepMonths <= 0 && rule.MinSizeKB <= 0 {
			continue
		}
		// Build WHERE clause with AND conditions
		where := "ds.strClipBoardFormat=?"
		args := []interface{}{rule.Format}
		if rule.KeepMonths > 0 {
			where += " AND m.lDate<?"
			args = append(args, cutoffForMonths(rule.KeepMonths))
		}
		if rule.MinSizeKB > 0 {
			where += " AND ds.data_size>?"
			args = append(args, int64(rule.MinSizeKB)*1024)
		}
		var cnt int
		var bytes int64
		db.QueryRow(fmt.Sprintf(`SELECT COUNT(DISTINCT ds.lParentID), COALESCE(SUM(ds.data_size),0)
			FROM DataSize ds JOIN Main m ON ds.lParentID=m.lID
			WHERE %s`, where), args...).Scan(&cnt, &bytes)
		if cnt > 0 {
			result.Details = append(result.Details, EstimateDetail{
				Format: rule.Format, KeepMonths: rule.KeepMonths, Clips: cnt, Bytes: bytes,
			})
			result.TotalBytes += bytes
			result.TotalClips += cnt
		}
	}

	return result, nil
}

func requireDittoClosed() error {
	if isDittoRunning() {
		return fmt.Errorf("Ditto 正在运行，请先关闭 Ditto\nDitto is running, please close it first")
	}
	return nil
}

func cutoffForMonths(months int) int64 {
	return time.Now().Unix() - int64(months)*30*86400
}

func (d *DB) deleteByIDs(db *sql.DB, ids []int) (int, error) {
	totalData := 0
	for i := 0; i < len(ids); i += 500 {
		end := min(i+500, len(ids))
		batch := ids[i:end]
		ph := makePlaceholders(len(batch))
		args := intsToArgs(batch)
		var cnt int
		_ = db.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM Data WHERE lParentID IN (%s)", ph), args...).Scan(&cnt)
		totalData += cnt
		if _, err := db.Exec(fmt.Sprintf("DELETE FROM Data WHERE lParentID IN (%s)", ph), args...); err != nil {
			return totalData, err
		}
		if _, err := db.Exec(fmt.Sprintf("DELETE FROM Main WHERE lID IN (%s)", ph), args...); err != nil {
			return totalData, err
		}
	}
	return totalData, nil
}

// Maximum allowed image dimensions/pixel count for safe decoding.
// Anything above this is treated as a corrupted DIB and skipped, to avoid
// runaway image.NewRGBA allocations (which would otherwise commit tens of GB
// of virtual memory and freeze Windows).
const (
	maxImageDim    = 16384            // 16K per side
	maxImagePixels = 64 * 1024 * 1024 // ~64M pixels (~256MB RGBA)
)

func (d *DB) exportDIBs(ids []int, exportPath string) int {
	if err := os.MkdirAll(exportPath, 0755); err != nil {
		return 0
	}
	adb, err := d.analysis()
	if err != nil {
		return 0
	}
	// Cap SQLite page cache to keep memory growth bounded during long export loops.
	_, _ = adb.Exec("PRAGMA cache_size=-2000") // ~2MB
	exported := 0
	dayCount := make(map[string]int)
	for i, id := range ids {
		var dib []byte
		var dateStr string
		err := adb.QueryRow(
			"SELECT d.ooData, strftime('%Y-%m-%d', m.lDate, 'unixepoch', 'localtime') FROM Data d JOIN Main m ON d.lParentID=m.lID WHERE d.lParentID=? AND d.strClipBoardFormat=? LIMIT 1",
			id, FmtDIB).Scan(&dib, &dateStr)
		if err != nil {
			continue
		}
		// Validate dimensions BEFORE handing the buffer to the decoder, so a
		// single corrupted DIB cannot cause a multi-GB allocation.
		if !isDIBSafe(dib) {
			dib = nil
			continue
		}
		pngData, err := dibToPNG(dib)
		dib = nil
		if err != nil {
			continue
		}
		dayCount[dateStr]++
		seq := dayCount[dateStr]
		filename := filepath.Join(exportPath, fmt.Sprintf("%s_%04d.png", dateStr, seq))
		if os.WriteFile(filename, pngData, 0644) == nil {
			exported++
		}
		pngData = nil
		// Periodically release SQLite/Go memory back to the OS so the process
		// RSS and the OS standby cache don't grow without bound.
		if (i+1)%100 == 0 {
			_, _ = adb.Exec("PRAGMA shrink_memory")
			runtime.GC()
			debug.FreeOSMemory()
		}
	}
	_, _ = adb.Exec("PRAGMA shrink_memory")
	runtime.GC()
	debug.FreeOSMemory()
	return exported
}

// isDIBSafe sanity-checks a CF_DIB blob's BITMAPINFOHEADER so we never call
// image.NewRGBA with absurd dimensions caused by a corrupted/truncated header.
func isDIBSafe(dib []byte) bool {
	if len(dib) < 40 {
		return false
	}
	w := int32(binary.LittleEndian.Uint32(dib[4:8]))
	h := int32(binary.LittleEndian.Uint32(dib[8:12]))
	if h < 0 {
		h = -h
	}
	if w <= 0 || h <= 0 {
		return false
	}
	if int(w) > maxImageDim || int(h) > maxImageDim {
		return false
	}
	if int64(w)*int64(h) > int64(maxImagePixels) {
		return false
	}
	return true
}

func collectIDs(rows *sql.Rows, set map[int]struct{}) {
	if rows == nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			set[id] = struct{}{}
		}
	}
}

func (d *DB) ExecuteCleanup(req CleanupRequest) (*CleanupResult, error) {
	if err := requireDittoClosed(); err != nil {
		return nil, err
	}

	backupPath := d.dbPath + ".bak"
	if err := copyFile(d.dbPath, backupPath); err != nil {
		return nil, fmt.Errorf("backup failed: %w", err)
	}

	db, err := d.openLive()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	deleteSet := make(map[int]struct{})

	// Use analysis DB for rule matching to leverage DataSize index
	adb, adbErr := d.analysis()

	for _, rule := range req.Rules {
		if rule.KeepMonths <= 0 && rule.MinSizeKB <= 0 {
			continue
		}
		where := "ds.strClipBoardFormat=?"
		args := []interface{}{rule.Format}
		if rule.KeepMonths > 0 {
			where += " AND m.lDate<?"
			args = append(args, cutoffForMonths(rule.KeepMonths))
		}
		if rule.MinSizeKB > 0 {
			where += " AND ds.data_size>?"
			args = append(args, int64(rule.MinSizeKB)*1024)
		}
		// Prefer analysis DB (has DataSize), fall back to live DB
		if adbErr == nil {
			rows, _ := adb.Query(fmt.Sprintf("SELECT DISTINCT ds.lParentID FROM DataSize ds JOIN Main m ON ds.lParentID=m.lID WHERE %s", where), args...)
			collectIDs(rows, deleteSet)
		} else {
			rows, _ := db.Query(fmt.Sprintf("SELECT DISTINCT d.lParentID FROM Data d JOIN Main m ON d.lParentID=m.lID WHERE %s",
				strings.Replace(where, "ds.", "d.", -1)), args...)
			collectIDs(rows, deleteSet)
		}
	}

	// Merge manually selected IDs
	for _, id := range req.ExtraIDs {
		deleteSet[id] = struct{}{}
	}

	if len(deleteSet) == 0 {
		return &CleanupResult{BackupPath: backupPath, DbSizeAfter: d.dbSize()}, nil
	}

	ids := make([]int, 0, len(deleteSet))
	for id := range deleteSet {
		ids = append(ids, id)
	}

	var exportedCount int
	if req.ExportPath != "" {
		exportedCount = d.exportDIBs(ids, req.ExportPath)
	}

	totalData, err := d.deleteByIDs(db, ids)
	if err != nil {
		return nil, err
	}

	_, _ = db.Exec("VACUUM")

	return &CleanupResult{
		DeletedClips:  len(ids),
		DeletedData:   totalData,
		BackupPath:    backupPath,
		DbSizeAfter:   d.dbSize(),
		ExportedCount: exportedCount,
		DeletedIDs:    ids,
	}, nil
}

// Helpers

func makePlaceholders(n int) string {
	if n == 0 {
		return ""
	}
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}

func intsToArgs(ids []int) []interface{} {
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return args
}

func copyFile(src, dst string) error {
	s, err := os.Open(src)
	if err != nil {
		return err
	}
	defer s.Close()
	d, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer d.Close()
	_, err = io.Copy(d, s)
	return err
}

func decodeUTF16LE(data []byte) string {
	if len(data) < 2 {
		return ""
	}
	u16 := make([]uint16, len(data)/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(data[i*2:])
	}
	// Trim null terminator
	for len(u16) > 0 && u16[len(u16)-1] == 0 {
		u16 = u16[:len(u16)-1]
	}
	return string(utf16.Decode(u16))
}

func decodeHDROP(data []byte) string {
	if len(data) < 20 {
		return ""
	}
	offset := binary.LittleEndian.Uint32(data[0:4])
	isWide := binary.LittleEndian.Uint32(data[16:20])
	if int(offset) >= len(data) {
		return ""
	}
	pathData := data[offset:]
	if isWide != 0 {
		text := decodeUTF16LE(pathData)
		return strings.ReplaceAll(strings.TrimRight(text, "\x00"), "\x00", "\n")
	}
	return strings.ReplaceAll(strings.TrimRight(string(pathData), "\x00"), "\x00", "\n")
}

func dibToBMP(dib []byte) []byte {
	if len(dib) < 40 {
		return dib
	}
	biSize := binary.LittleEndian.Uint32(dib[0:4])
	bpp := binary.LittleEndian.Uint16(dib[14:16])
	compression := binary.LittleEndian.Uint32(dib[16:20])

	ctSize := 0
	if bpp <= 8 {
		clrUsed := int(binary.LittleEndian.Uint32(dib[32:36]))
		if clrUsed == 0 {
			clrUsed = 1 << bpp
		}
		ctSize = clrUsed * 4
	}

	maskSize := 0
	if compression == 3 && bpp >= 16 {
		maskSize = 12
	}

	pixelOffset := 14 + int(biSize) + ctSize + maskSize
	fileSize := 14 + len(dib)

	header := make([]byte, 14)
	header[0], header[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(header[2:6], uint32(fileSize))
	binary.LittleEndian.PutUint32(header[10:14], uint32(pixelOffset))

	return append(header, dib...)
}

func dibToPNG(dib []byte) ([]byte, error) {
	bmpData := dibToBMP(dib)
	img, err := decodeBMP(bmpData)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func maskShift(mask uint32) uint {
	if mask == 0 {
		return 0
	}
	s := uint(0)
	for mask&1 == 0 {
		mask >>= 1
		s++
	}
	return s
}

func maskMax(mask uint32) uint8 {
	if mask == 0 {
		return 0
	}
	v := mask >> maskShift(mask)
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func maskExtract(val, mask uint32) uint8 {
	if mask == 0 {
		return 0
	}
	raw := uint32(uint8((val & mask) >> maskShift(mask)))
	mx := uint32(maskMax(mask))
	if mx == 0 {
		return 0
	}
	return uint8(raw * 255 / mx)
}

// Simple BMP decoder for uncompressed 24/32-bit BMPs
func decodeBMP(data []byte) (image.Image, error) {
	if len(data) < 54 || data[0] != 'B' || data[1] != 'M' {
		return nil, fmt.Errorf("not a BMP")
	}

	pixelOffset := int(binary.LittleEndian.Uint32(data[10:14]))
	width := int(int32(binary.LittleEndian.Uint32(data[18:22])))
	height := int(int32(binary.LittleEndian.Uint32(data[22:26])))
	bpp := int(binary.LittleEndian.Uint16(data[28:30]))
	compression := binary.LittleEndian.Uint32(data[30:34])

	absH := height
	if absH < 0 {
		absH = -absH
	}
	if width <= 0 || absH <= 0 || width > maxImageDim || absH > maxImageDim {
		return nil, fmt.Errorf("BMP dimensions out of range: %dx%d", width, height)
	}
	if int64(width)*int64(absH) > int64(maxImagePixels) {
		return nil, fmt.Errorf("BMP too large: %dx%d", width, absH)
	}

	rMask := uint32(0x00FF0000)
	gMask := uint32(0x0000FF00)
	bMask := uint32(0x000000FF)
	aMask := uint32(0xFF000000)

	if compression == 3 { // BI_BITFIELDS
		maskOff := 54
		if maskOff+12 > len(data) {
			return nil, fmt.Errorf("BMP too short for bitfield masks")
		}
		rMask = binary.LittleEndian.Uint32(data[maskOff : maskOff+4])
		gMask = binary.LittleEndian.Uint32(data[maskOff+4 : maskOff+8])
		bMask = binary.LittleEndian.Uint32(data[maskOff+8 : maskOff+12])
		if maskOff+16 <= len(data) {
			aMask = binary.LittleEndian.Uint32(data[maskOff+12 : maskOff+16])
		}
	} else if compression != 0 {
		return nil, fmt.Errorf("compressed BMP not supported (compression=%d)", compression)
	}

	topDown := height < 0
	if topDown {
		height = -height
	}

	img := image.NewRGBA(image.Rect(0, 0, width, height))

	bytesPerPixel := bpp / 8
	rowSize := (width*bytesPerPixel + 3) & ^3 // 4-byte aligned

	pixels := data[pixelOffset:]

	isStandard := bpp == 32 && rMask == 0x00FF0000 && gMask == 0x0000FF00 && bMask == 0x000000FF

	for y := 0; y < height; y++ {
		srcY := y
		dstY := height - 1 - y
		if topDown {
			dstY = y
		}

		rowStart := srcY * rowSize
		if rowStart+width*bytesPerPixel > len(pixels) {
			break
		}

		for x := 0; x < width; x++ {
			off := rowStart + x*bytesPerPixel
			dstOff := (dstY*width + x) * 4

			if dstOff+3 >= len(img.Pix) {
				break
			}

			switch bpp {
			case 24:
				img.Pix[dstOff+0] = pixels[off+2] // R
				img.Pix[dstOff+1] = pixels[off+1] // G
				img.Pix[dstOff+2] = pixels[off+0] // B
				img.Pix[dstOff+3] = 255            // A
			case 32:
				if isStandard {
					img.Pix[dstOff+0] = pixels[off+2]
					img.Pix[dstOff+1] = pixels[off+1]
					img.Pix[dstOff+2] = pixels[off+0]
					img.Pix[dstOff+3] = pixels[off+3]
				} else {
					val := binary.LittleEndian.Uint32(pixels[off : off+4])
					img.Pix[dstOff+0] = maskExtract(val, rMask)
					img.Pix[dstOff+1] = maskExtract(val, gMask)
					img.Pix[dstOff+2] = maskExtract(val, bMask)
					img.Pix[dstOff+3] = maskExtract(val, aMask)
				}
			}
		}
	}

	return img, nil
}
