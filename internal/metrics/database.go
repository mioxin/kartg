package metrics

import (
	"gorm.io/gorm"
	gormprometheus "gorm.io/plugin/prometheus"
)

var (
	GORMPrometheus *gormprometheus.Prometheus
)

func init() {
	GORMPrometheus = gormprometheus.New(gormprometheus.Config{
		DBName:          "kartg",
		RefreshInterval: 15,
		StartServer:     false,
		MetricsCollector: []gormprometheus.MetricsCollector{},
	})
}

func RegisterGORMCallbacks(db *gorm.DB) error {
	return db.Use(GORMPrometheus)
}

func RegisterGORMCallbacksWithCustomMetrics(db *gorm.DB) error {
	if err := db.Use(GORMPrometheus); err != nil {
		return err
	}

	if err := db.Callback().Query().After("gorm:query").Register("metrics:query_duration", func(d *gorm.DB) {
		if d.Error != nil {
			return
		}
	}); err != nil {
		return err
	}

	if err := db.Callback().Create().After("gorm:create").Register("metrics:create_duration", func(d *gorm.DB) {
		if d.Error != nil {
			return
		}
	}); err != nil {
		return err
	}

	if err := db.Callback().Update().After("gorm:update").Register("metrics:update_duration", func(d *gorm.DB) {
		if d.Error != nil {
			return
		}
	}); err != nil {
		return err
	}

	if err := db.Callback().Delete().After("gorm:delete").Register("metrics:delete_duration", func(d *gorm.DB) {
		if d.Error != nil {
			return
		}
	}); err != nil {
		return err
	}

	return nil
}
