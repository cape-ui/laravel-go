package filemanager

import (
	"context"
	"errors"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/db"
)

const (
	defaultMaxUploadKilobytes  = 512_000
	defaultMaxRequestKilobytes = 4 * defaultMaxUploadKilobytes
	defaultTrashDays           = 30
)

type Config struct {
	PageRoute           string
	RouteNamePrefix     string
	Access              func(ctx context.Context) (bool, error)
	Transfer            func(ctx context.Context) (bool, error)
	Volumes             []Volume
	People              func(ctx context.Context, ids []int64) (map[int64]Person, error)
	Tables              Tables
	TrashDays           int
	HashSalt            string
	ExtractText         bool
	OCR                 bool
	OCRLanguages        string
	MaxUploadKilobytes  int
	MaxRequestKilobytes int
}

type Person struct {
	Name   string
	Avatar string
}

type FileManager struct {
	configure   []func(cfg *Config)
	cfg         Config
	environment string
}

func New(configure ...func(cfg *Config)) *FileManager {
	return &FileManager{configure: configure}
}

func From(ctx context.Context) *FileManager {
	return laravel.ServicesOf[*FileManager](ctx)
}

func (m *FileManager) Register(app *laravel.Registrar) error {
	env := app.Env()
	m.cfg = Config{
		PageRoute:           "files",
		Volumes:             []Volume{{Key: "files", Name: "Files", Disk: env.String("FILEMANAGER_DISK", "filemanager")}},
		TrashDays:           defaultTrashDays,
		HashSalt:            env.String("FILEMANAGER_HASH_SALT", env.String("MEDIA_HASH_SALT")),
		ExtractText:         true,
		OCR:                 true,
		OCRLanguages:        "eng",
		MaxUploadKilobytes:  defaultMaxUploadKilobytes,
		MaxRequestKilobytes: defaultMaxRequestKilobytes,
	}
	for _, change := range m.configure {
		change(&m.cfg)
	}
	m.cfg.Tables = m.cfg.Tables.orDefaults()
	m.environment = string(app.Config().App.Env)

	if m.cfg.HashSalt == "" {
		return errors.New("filemanager: set FILEMANAGER_HASH_SALT, the salt that keeps storage paths unguessable")
	}
	if err := checkVolumes(m.cfg.Volumes, app.Config().Filesystems.Disks); err != nil {
		return fmt.Errorf("filemanager: %w", err)
	}

	app.Services(m)
	app.Jobs(ExtractFileText{})
	app.Commands(&purgeTrash{}, &scanVolumes{}, &extractTexts{}, &measureImages{})

	return nil
}

func (m *FileManager) people(ctx context.Context, ids []int64) (map[int64]Person, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if m.cfg.People != nil {
		return m.cfg.People(ctx, ids)
	}

	users, err := db.Table(m.cfg.Tables.Users).Select("id", "name").WhereIn("id", ids).Get[struct {
		ID   int64
		Name string
	}](ctx)
	if err != nil {
		return nil, err
	}

	people := make(map[int64]Person, len(users))
	for _, user := range users {
		people[user.ID] = Person{Name: user.Name}
	}

	return people, nil
}

func allowed(ctx context.Context, rule func(ctx context.Context) (bool, error)) (bool, error) {
	if rule == nil {
		return true, nil
	}

	return rule(ctx)
}
