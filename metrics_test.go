package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/parMaster/rpid/storage/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Metrics(t *testing.T) {
	ms := NewMetricsStore(newTestStore(t))
	w := &Worker{data: historical{}, metrics: ms, store: ms}
	ctx := context.Background()

	for _, d := range []model.Data{
		{Module: "main", Topic: "temp", Value: "35066"},
		{Module: "main", Topic: "rpm", Value: "0"},
		{Module: "system", Topic: "la5m", Value: "0.15"},
		{Module: "bmp280", Topic: "pressure", Value: "1005.76"},
		{Module: "bmp280", Topic: "temp", Value: "25.19"},
		{Module: "htu21", Topic: "temp", Value: "24.92"},
		{Module: "htu21", Topic: "humidity", Value: "37.56"},
		{Module: "htu21", Topic: "humidity", Value: "38.23"}, // the last reading wins
		{Module: "testqwe", Topic: "x", Value: "1"},           // not a gauge, ignored
	} {
		require.NoError(t, w.store.Write(ctx, d))
	}

	srv := httptest.NewServer(w.router())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/metrics")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, resp.Header.Get("Content-Type"), "text/plain")
	assert.Equal(t, `# TYPE rpid_cpu_temp_celsius gauge
rpid_cpu_temp_celsius 35.066
# TYPE rpid_fan_rpm gauge
rpid_fan_rpm 0
# TYPE rpid_humidity_percent gauge
rpid_humidity_percent{sensor="htu21"} 38.23
# TYPE rpid_load_average_5m gauge
rpid_load_average_5m 0.15
# TYPE rpid_pressure_hpa gauge
rpid_pressure_hpa{sensor="bmp280"} 1005.76
# TYPE rpid_temperature_celsius gauge
rpid_temperature_celsius{sensor="bmp280"} 25.19
rpid_temperature_celsius{sensor="htu21"} 24.92
`, string(body))

	// the writes still reach the database
	rows, err := ms.Read(ctx, "htu21")
	require.NoError(t, err)
	assert.Len(t, rows, 3)
}

func Test_MetricsWithoutStorage(t *testing.T) {
	w := &Worker{data: historical{}}
	srv := httptest.NewServer(w.router())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/metrics")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
}
