package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/parMaster/rpid/storage/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"periph.io/x/conn/v3/physic"
)

// reading is 22.87°C, 24.63%rH, 1005.76 hPa
var reading = physic.Env{
	Temperature: physic.ZeroCelsius + 22870*physic.MilliKelvin,
	Humidity:    2463 * physic.PercentRH / 100,
	Pressure:    100576 * physic.Pascal,
}

func newTestStore(t *testing.T) *sqlite.SQLiteStorage {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	store, err := sqlite.NewStorage(ctx, "file:"+filepath.Join(t.TempDir(), "data.db")+"?mode=rwc")
	require.NoError(t, err)
	return store
}

func topics(t *testing.T, store *sqlite.SQLiteStorage, module string) map[string]string {
	t.Helper()
	rows, err := store.Read(context.Background(), module)
	require.NoError(t, err)
	out := map[string]string{}
	for _, r := range rows {
		out[r.Topic] = r.Value
	}
	return out
}

func Test_Htu21Record(t *testing.T) {
	store := newTestStore(t)
	r := &Htu21Reporter{data: historical{"humidity": {}, "temp": {}}, store: store}

	require.NoError(t, r.record(context.Background(), reading))

	assert.Equal(t, map[string]string{"humidity": "24.63", "temp": "22.87"}, topics(t, store, "htu21"))
	// memory keeps its old units, so /charts is unchanged
	assert.Equal(t, historical{"humidity": {246}, "temp": {22870}}, r.data)
}

func Test_Bmp280Record(t *testing.T) {
	store := newTestStore(t)
	r := &Bmp280Reporter{data: map[string][]ShortFloat{"pressure": {}, "temp": {}}, store: store}

	require.NoError(t, r.record(context.Background(), reading))

	assert.Equal(t, map[string]string{"pressure": "1005.76", "temp": "22.87"}, topics(t, store, "bmp280"))
	assert.Equal(t, map[string][]ShortFloat{"pressure": {1005.76}, "temp": {22.87}}, r.data)
}

func Test_RecordWithoutStore(t *testing.T) {
	h := &Htu21Reporter{data: historical{"humidity": {}, "temp": {}}}
	assert.NoError(t, h.record(context.Background(), reading))
	assert.Len(t, h.data["humidity"], 1)

	b := &Bmp280Reporter{data: map[string][]ShortFloat{"pressure": {}, "temp": {}}}
	assert.NoError(t, b.record(context.Background(), reading))
	assert.Len(t, b.data["pressure"], 1)
}
