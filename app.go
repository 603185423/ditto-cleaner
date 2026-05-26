package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var errNoDB = fmt.Errorf("no database loaded")

type App struct {
	ctx context.Context
	db  *DB
}

func NewApp() *App {
	return &App{}
}

func (a *App) requireDB() (*DB, error) {
	if a.db == nil {
		return nil, errNoDB
	}
	return a.db, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) GetDbPath() string {
	if a.db == nil {
		return ""
	}
	return a.db.dbPath
}

func (a *App) CheckDefaultDB() DbInfo {
	appData := os.Getenv("APPDATA")
	path := filepath.Join(appData, "Ditto", "Ditto.db")
	info, err := os.Stat(path)
	if err != nil {
		return DbInfo{Path: path, Exists: false}
	}
	return DbInfo{Path: path, Size: info.Size(), Exists: true}
}

func (a *App) SelectDatabase() (*DbInfo, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择 Ditto 数据库 Select Ditto Database",
		Filters: []runtime.FileFilter{
			{DisplayName: "SQLite Database", Pattern: "*.db"},
			{DisplayName: "All Files", Pattern: "*.*"},
		},
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	return &DbInfo{Path: path, Size: info.Size(), Exists: true}, nil
}

func (a *App) SelectFolder() (string, error) {
	path, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择图片导出文件夹 Select Export Folder",
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

func (a *App) StartScan(path string) error {
	a.db = NewDB(path)
	return a.db.CopyForAnalysis()
}

func (a *App) Rescan() error {
	db, err := a.requireDB()
	if err != nil {
		return err
	}
	return db.CopyForAnalysis()
}

func (a *App) GetOverview() (*Overview, error) {
	db, err := a.requireDB()
	if err != nil {
		return nil, err
	}
	return db.GetOverview()
}

func (a *App) GetFormatStats() ([]FormatStat, error) {
	db, err := a.requireDB()
	if err != nil {
		return nil, err
	}
	return db.GetFormatStats()
}

func (a *App) GetClipsPage(page, size int, format, search string) (*ClipsPage, error) {
	db, err := a.requireDB()
	if err != nil {
		return nil, err
	}
	return db.GetClipsPage(page, size, format, search)
}

func (a *App) GetClipDetail(clipId int) (*ClipDetail, error) {
	db, err := a.requireDB()
	if err != nil {
		return nil, err
	}
	return db.GetClipDetail(clipId)
}

func (a *App) GetClipPreview(clipId int, format string) (string, error) {
	db, err := a.requireDB()
	if err != nil {
		return "", err
	}
	return db.GetClipPreview(clipId, format)
}

func (a *App) DownloadClip(clipId int, format string) error {
	if _, err := a.requireDB(); err != nil {
		return err
	}

	ext := ExtForFormat(format)

	savePath, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "另存为 Save As",
		DefaultFilename: fmt.Sprintf("clip_%d%s", clipId, ext),
	})
	if err != nil {
		return err
	}
	if savePath == "" {
		return nil // cancelled
	}

	data, err := a.db.GetClipRawForDownload(clipId, format)
	if err != nil {
		return err
	}

	return os.WriteFile(savePath, data, 0644)
}

func (a *App) EstimateCleanup(rulesJSON string) (*EstimateResult, error) {
	if _, err := a.requireDB(); err != nil {
		return nil, err
	}
	var req CleanupRequest
	if err := json.Unmarshal([]byte(rulesJSON), &req); err != nil {
		return nil, err
	}
	return a.db.EstimateCleanup(req)
}

func (a *App) ExecuteCleanup(rulesJSON string) (*CleanupResult, error) {
	if _, err := a.requireDB(); err != nil {
		return nil, err
	}
	var req CleanupRequest
	if err := json.Unmarshal([]byte(rulesJSON), &req); err != nil {
		return nil, err
	}
	result, err := a.db.ExecuteCleanup(req)
	if err != nil {
		return nil, err
	}
	_ = a.db.RefreshAnalysis(result.DeletedIDs)
	return result, nil
}

func configPath() string {
	return filepath.Join(os.Getenv("APPDATA"), "Ditto", "ditto_cleaner_config.json")
}

func (a *App) SaveConfig(configJSON string) error {
	return os.WriteFile(configPath(), []byte(configJSON), 0644)
}

func (a *App) LoadConfig() string {
	data, err := os.ReadFile(configPath())
	if err != nil {
		return ""
	}
	return string(data)
}
