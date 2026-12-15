package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strconv"
	"sync"

	"github.com/parMaster/rpid/storage"
	"github.com/parMaster/rpid/storage/model"
)

// gauge says how one stored (module, topic) shows up in /metrics
type gauge struct {
	name   string
	labels string  // Prometheus label set, e.g. `sensor="bmp280"`, or empty
	scale  float64 // the stored value is multiplied by it
}

var gauges = map[[2]string]gauge{
	{"main", "temp"}:       {name: "rpid_cpu_temp_celsius", scale: 0.001}, // stored in m°C
	{"main", "rpm"}:        {name: "rpid_fan_rpm", scale: 1},
	{"system", "la5m"}:     {name: "rpid_load_average_5m", scale: 1},
	{"bmp280", "pressure"}: {name: "rpid_pressure_hpa", labels: `sensor="bmp280"`, scale: 1},
	{"bmp280", "temp"}:     {name: "rpid_temperature_celsius", labels: `sensor="bmp280"`, scale: 1},
	{"htu21", "temp"}:      {name: "rpid_temperature_celsius", labels: `sensor="htu21"`, scale: 1},
	{"htu21", "humidity"}:  {name: "rpid_humidity_percent", labels: `sensor="htu21"`, scale: 1},
}

// MetricsStore wraps a Storer: every write also sets the matching gauge,
// so /metrics shows the same last reading that went to the database.
type MetricsStore struct {
	storage.Storer
	mx   sync.Mutex
	last map[gauge]float64
}

func NewMetricsStore(s storage.Storer) *MetricsStore {
	return &MetricsStore{Storer: s, last: map[gauge]float64{}}
}

func (m *MetricsStore) Write(ctx context.Context, d model.Data) error {
	err := m.Storer.Write(ctx, d)
	g, ok := gauges[[2]string{d.Module, d.Topic}]
	if !ok {
		return err
	}
	v, perr := strconv.ParseFloat(d.Value, 64)
	if perr != nil {
		return err
	}
	m.mx.Lock()
	m.last[g] = v * g.scale
	m.mx.Unlock()
	return err
}

// WriteMetrics writes the last readings in the Prometheus text format
func (m *MetricsStore) WriteMetrics(w io.Writer) error {
	m.mx.Lock()
	byName := map[string][]string{}
	for g, v := range m.last {
		series := g.name
		if g.labels != "" {
			series += "{" + g.labels + "}"
		}
		byName[g.name] = append(byName[g.name], series+" "+strconv.FormatFloat(v, 'f', -1, 64))
	}
	m.mx.Unlock()

	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		lines := byName[n]
		sort.Strings(lines)
		if _, err := fmt.Fprintf(w, "# TYPE %s gauge\n", n); err != nil {
			return err
		}
		for _, l := range lines {
			if _, err := fmt.Fprintln(w, l); err != nil {
				return err
			}
		}
	}
	return nil
}
