package main

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/parMaster/htu21"
	"github.com/parMaster/rpid/config"
	"github.com/parMaster/rpid/storage"
	"github.com/parMaster/rpid/storage/model"
	"periph.io/x/conn/v3/i2c"
	"periph.io/x/conn/v3/physic"
)

type Htu21Reporter struct {
	data        historical
	cfg         config.HTU21
	htu21Data   physic.Env
	htu21Device *htu21.Dev
	i2cBus      i2c.BusCloser
	mx          sync.Mutex
	store       storage.Storer
}

func LoadHtu21Reporter(cfg config.HTU21, i2cBus i2c.BusCloser, store storage.Storer) (*Htu21Reporter, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("Htu21Reporter is not enabled")
	}
	data := historical{
		"humidity": {}, // humidity from HTU21 in tenths of a percent (246 = 24.6%)
		"temp":     {}, // temperature from HTU21 in m°C
	}

	htu21Device, err := htu21.NewI2C(i2cBus, cfg.Htu21Addr)
	if err != nil {
		return nil, fmt.Errorf("[ERROR] failed to initialize htu21: %v", err)
	}
	h := &Htu21Reporter{data: data, htu21Device: htu21Device, i2cBus: i2cBus, cfg: cfg}
	if store != nil {
		log.Printf("[DEBUG] Htu21Reporter: using storage (%T)", store)
		h.store = store
	}
	return h, nil
}

func (r *Htu21Reporter) Name() string {
	return "htu21"
}

func (r *Htu21Reporter) Collect(ctx context.Context) error {
	if err := r.htu21Device.Sense(&r.htu21Data); err != nil {
		return err
	}
	log.Printf("[DEBUG] HTU21: %8s | %s \n", r.htu21Data.Temperature, r.htu21Data.Humidity)
	return r.record(ctx, r.htu21Data)
}

// record keeps one reading in memory and writes it to the store, if there is one.
// Memory keeps the old units for /fullData; the store gets % and °C.
func (r *Htu21Reporter) record(ctx context.Context, env physic.Env) error {
	humidTenthPct := env.Humidity / 10000
	tempMilliC := int64(env.Temperature-physic.ZeroCelsius) / 1000000

	r.mx.Lock()
	r.data["humidity"] = append(r.data["humidity"], int(humidTenthPct))
	r.data["temp"] = append(r.data["temp"], int(tempMilliC))
	r.mx.Unlock()

	if r.store == nil {
		return nil
	}
	humidPct := ShortFloat(env.Humidity) / ShortFloat(physic.PercentRH)
	tempC := ShortFloat(env.Temperature-physic.ZeroCelsius) / ShortFloat(physic.Kelvin)
	for _, d := range []model.Data{
		{Module: r.Name(), Topic: "humidity", Value: humidPct.String()},
		{Module: r.Name(), Topic: "temp", Value: tempC.String()},
	} {
		if err := r.store.Write(ctx, d); err != nil {
			return fmt.Errorf("[ERROR] Htu21Reporter: failed to write to storage: %w", err)
		}
	}
	return nil
}

func (r *Htu21Reporter) Report() (interface{}, error) {
	r.mx.Lock()
	defer r.mx.Unlock()
	return r.data, nil
}
