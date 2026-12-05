package data

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/core"
)

func sampleWithLanguages() Bundle {
	b := sample()
	b.Languages = []core.Language{{Name: "German", Code: "de", Keys: [][2]string{{"Gegenstandsklasse", "Item Class"}}}}
	return b
}

func TestWriteDirWithLanguagesRoundTrips(t *testing.T) {
	dir := t.TempDir()
	b := sampleWithLanguages()
	src := sources()
	src.L10n = []string{"https://example.invalid/l10n"}
	m, err := WriteDir(dir, &b, src, "2026-01-01T00:00:00Z", nil)
	require.NoError(t, err)
	require.NotNil(t, m.L10n)
	assert.Equal(t, "l10n.json.zst", m.L10n.File)
	assert.Equal(t, 1, m.L10n.Records)
	assert.Equal(t, src.L10n, m.L10n.Sources)

	d, err := LoadDir(dir)
	require.NoError(t, err)
	require.Len(t, d.Bundle().Languages, 1)
	got := d.Bundle().Languages[0]
	assert.Equal(t, "de", got.Code)
	assert.Equal(t, b.Languages[0].Keys, got.Keys)
	assert.Nil(t, d.Manifest.GameVersion)
}

func TestWriteDirReportsEachAssetWriteError(t *testing.T) {
	for _, file := range []string{"stats.json.zst", "bases.json.zst", "uniques.json.zst", "statics.json.zst", "l10n.json.zst"} {
		t.Run(file, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(dir, file), 0o755))
			b := sampleWithLanguages()
			_, err := WriteDir(dir, &b, sources(), "", nil)
			assertAssetError(t, err, file, "write")
			assert.NoFileExists(t, filepath.Join(dir, manifestFile))
		})
	}
}

func TestLoadDirReportsEachMissingAsset(t *testing.T) {
	for _, file := range []string{"stats.json.zst", "bases.json.zst", "uniques.json.zst", "statics.json.zst", "l10n.json.zst"} {
		t.Run(file, func(t *testing.T) {
			dir := t.TempDir()
			b := sampleWithLanguages()
			_, err := WriteDir(dir, &b, sources(), "", nil)
			require.NoError(t, err)
			require.NoError(t, os.Remove(filepath.Join(dir, file)))
			_, err = LoadDir(dir)
			assertAssetError(t, err, file, "read")
		})
	}
}

func TestLoadDirRejectsAnInvalidManifest(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, manifestFile), []byte("{"), 0o600))
	_, err := LoadDir(dir)
	assertAssetError(t, err, manifestFile, "decode")
}

func TestEncodeAssetRejectsUnencodableRecords(t *testing.T) {
	_, _, err := encodeAsset("x.json.zst", nil, []float64{math.NaN()})
	assertAssetError(t, err, "x.json.zst", "encode")
}

func TestUnknownModKindHasNoStatKinds(t *testing.T) {
	assert.Nil(t, statKinds(core.ModKind("pseudo")))
	assert.Empty(t, sampleData(t).StatsByTemplate("# to maximum Life", core.ModKind("pseudo")))
}
