package config

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type databaseProfile struct {
	Score int64
}

var databaseScoreWeights = map[string]int64{
	"ai_user":             10,
	"ai_identity":         5,
	"ai_conversation":     100,
	"ai_chat":             5,
	"ai_message":          10,
	"ai_knowledge_base":   50,
	"ai_knowledge_document": 10,
	"platform_file":       20,
	"ai_provider":         5,
}

func databasePathCandidates(savedPath string) []string {
	candidates := make([]string, 0, 16)
	seen := make(map[string]struct{})
	add := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		clean := filepath.Clean(path)
		if _, exists := seen[clean]; exists {
			return
		}
		seen[clean] = struct{}{}
		candidates = append(candidates, clean)
	}

	add(os.Getenv("PINGTAI_DB_PATH"))
	add(savedPath)
	add(persistentDatabasePath())
	add(legacyDatabasePath())
	add(filepath.Join(string(filepath.Separator), "var", "lib", "pingtai", "pingtai.db"))

	for _, dir := range releaseDirectories() {
		add(filepath.Join(dir, "data", "pingtai.db"))
		add(filepath.Join(dir, "pingtai.db"))

		configPath := filepath.Join(dir, "pingtai-config.json")
		contents, err := os.ReadFile(configPath)
		if err != nil {
			continue
		}
		var saved struct {
			DatabasePath string
		}
		if json.Unmarshal(contents, &saved) != nil || strings.TrimSpace(saved.DatabasePath) == "" {
			continue
		}
		path := strings.TrimSpace(saved.DatabasePath)
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		add(path)
	}
	return candidates
}

func bestExistingDatabasePath(candidates []string) string {
	bestPath := ""
	var bestScore int64
	for _, path := range candidates {
		profile, valid := inspectDatabase(path)
		if !valid {
			continue
		}
		if bestPath == "" || profile.Score > bestScore {
			bestPath = path
			bestScore = profile.Score
		}
	}
	if bestPath != "" {
		return bestPath
	}
	// Preserve the old fallback behavior for a file that exists but cannot be
	// inspected yet; database.Open will report any actual corruption.
	for _, path := range candidates {
		if databaseFileExists(path) {
			return path
		}
	}
	return ""
}

func inspectDatabase(path string) (databaseProfile, bool) {
	if !databaseFileExists(path) {
		return databaseProfile{}, false
	}
	dsn, err := readOnlySQLiteDSN(path)
	if err != nil {
		return databaseProfile{}, false
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return databaseProfile{}, false
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return databaseProfile{}, false
	}
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table'")
	if err != nil {
		return databaseProfile{}, false
	}
	tables := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return databaseProfile{}, false
		}
		tables[name] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return databaseProfile{}, false
	}
	if err := rows.Close(); err != nil {
		return databaseProfile{}, false
	}
	// These three tables identify a Pingtai conversation database. A random
	// SQLite file must never be selected as the platform's active database.
	if !tables["ai_user"] || !tables["ai_conversation"] || !tables["ai_message"] {
		return databaseProfile{}, false
	}

	profile := databaseProfile{}
	for table, weight := range databaseScoreWeights {
		if !tables[table] {
			continue
		}
		var count int64
		query := fmt.Sprintf("SELECT COUNT(*) FROM %s", table)
		if err := db.QueryRowContext(ctx, query).Scan(&count); err != nil {
			return databaseProfile{}, false
		}
		profile.Score += count * weight
	}
	return profile, true
}

func readOnlySQLiteDSN(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	uriPath := filepath.ToSlash(absolute)
	if runtime.GOOS == "windows" && len(uriPath) >= 2 && uriPath[1] == ':' {
		uriPath = "/" + uriPath
	}
	uri := url.URL{Scheme: "file", Path: uriPath, RawQuery: "mode=ro"}
	return uri.String(), nil
}

func releaseDirectories() []string {
	root := executableDir()
	if root == "" {
		return nil
	}
	dirs := make([]string, 0, 32)
	seen := make(map[string]struct{})
	add := func(path string) {
		if path == "" {
			return
		}
		clean := filepath.Clean(path)
		if _, exists := seen[clean]; exists {
			return
		}
		seen[clean] = struct{}{}
		dirs = append(dirs, clean)
	}
	add(root)

	parents := []string{filepath.Dir(root), filepath.Dir(filepath.Dir(root))}
	for _, parent := range parents {
		if parent == "" || parent == string(filepath.Separator) {
			continue
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := strings.ToLower(entry.Name())
			isReleaseFolder := strings.HasPrefix(name, "pingtai") ||
				name == "releases" || name == "versions" || name == "archive"
			if !isReleaseFolder {
				continue
			}
			dir := filepath.Join(parent, entry.Name())
			add(dir)
			if name != "releases" && name != "versions" && name != "archive" {
				continue
			}
			children, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, child := range children {
				if child.IsDir() {
					add(filepath.Join(dir, child.Name()))
				}
			}
		}
	}
	return dirs
}

func findPreviousSettingsPath() string {
	current := filepath.Clean(SettingsPath())
	bestPath := ""
	var bestScore int64 = -1
	var bestModified time.Time

	for _, dir := range releaseDirectories() {
		candidate := filepath.Join(dir, "pingtai-config.json")
		if filepath.Clean(candidate) == current {
			continue
		}
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		contents, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		var saved struct {
			DatabasePath string
		}
		if json.Unmarshal(contents, &saved) != nil {
			continue
		}
		if strings.TrimSpace(saved.DatabasePath) == "" && !databaseFileExists(filepath.Join(dir, "data", "pingtai.db")) {
			continue
		}

		score := int64(0)
		paths := []string{filepath.Join(dir, "data", "pingtai.db")}
		if strings.TrimSpace(saved.DatabasePath) != "" {
			path := strings.TrimSpace(saved.DatabasePath)
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			paths = append([]string{path}, paths...)
		}
		for _, path := range paths {
			if profile, valid := inspectDatabase(path); valid && profile.Score > score {
				score = profile.Score
			}
		}
		if bestPath == "" || score > bestScore || (score == bestScore && info.ModTime().After(bestModified)) {
			bestPath = candidate
			bestScore = score
			bestModified = info.ModTime()
		}
	}
	return bestPath
}
