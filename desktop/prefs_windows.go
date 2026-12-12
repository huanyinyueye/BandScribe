package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"bandscribe/internal/appdata"
)

// userPrefs are the choices on 設定 beyond appearance: 進階模式 and where
// downloads go. Models (and the PDF engine, which lives in the model cache)
// reach the backend through BANDSCRIBE_MODEL_CACHE, set before it starts, so
// a new model folder applies from the next launch.
type userPrefs struct {
	Advanced bool   `json:"advanced"`
	Models   string `json:"models,omitempty"`
	Exports  string `json:"exports,omitempty"`
	// Language is "zh-TW", "en", or empty to follow Windows.
	Language string `json:"language,omitempty"`
	// UpdateCheck turns off the launch check for a new release; unset means on.
	UpdateCheck *bool `json:"update_check,omitempty"`
}

func (p userPrefs) autoUpdateCheck() bool { return p.UpdateCheck == nil || *p.UpdateCheck }

var (
	prefs         userPrefs
	modelsAtStart string
)

func prefsFile() string {
	file, err := appdata.Path("settings.json")
	if err != nil {
		return ""
	}
	return file
}

func init() {
	// Runs before anything else reads the app's folders: older releases kept
	// them in %APPDATA% and ~/.cache, and MyGo's own user data goes there too.
	appdata.Migrate()
	if root, err := appdata.Root(); err == nil {
		mygo.App.SetPath(mygo.PathUserData, root)
	}
	if file := prefsFile(); file != "" {
		if data, err := os.ReadFile(file); err == nil {
			if err := json.Unmarshal(data, &prefs); err != nil {
				log.Printf("Read settings: %v", err)
			}
		}
	}
	// An explicit environment variable still wins over the saved folder.
	if prefs.Models != "" && os.Getenv("BANDSCRIBE_MODEL_CACHE") == "" {
		os.Setenv("BANDSCRIBE_MODEL_CACHE", prefs.Models)
	}
	modelsAtStart = prefs.Models
}

func savePrefs() {
	file := prefsFile()
	if file == "" {
		return
	}
	data, _ := json.MarshalIndent(prefs, "", "  ")
	err := os.MkdirAll(filepath.Dir(file), 0o755)
	if err == nil {
		err = os.WriteFile(file, data, 0o644)
	}
	if err != nil {
		log.Printf("Save settings: %v", err)
	}
}

func defaultExports() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "BandScribe")
	}
	return filepath.Join(home, "Documents", "BandScribe")
}

func exportsDir() string {
	if prefs.Exports != "" {
		return prefs.Exports
	}
	return defaultExports()
}

// pickFolder asks for a directory and hands it to done on the UI thread.
func (app *desktopApp) pickFolder(title, current string, done func(string)) {
	app.background(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: app.window, Title: title, DefaultPath: current, Directory: true})
		app.update(func() {
			if err != nil {
				app.fail(err)
				return
			}
			if len(paths) > 0 && paths[0] != "" {
				done(paths[0])
			}
		})
	})
}

func (app *desktopApp) openPath(path string) {
	app.background(func() {
		if err := os.MkdirAll(path, 0o755); err != nil {
			app.update(func() { app.fail(err) })
			return
		}
		err := mygo.Shell.OpenPath(path)
		app.update(func() { app.fail(err) })
	})
}

// prefsView is 設定's card for 進階模式 and the storage folders.
func (app *desktopApp) prefsView(c *ui.Context) {
	theme := c.Theme()
	card(c).Gap(12).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			subheading(c, tr("common.language"))
			hint(c, tr("common.languageTip"))
			ui.Box(c).Grow(1)
			languages := []selectOption{{"", tr("common.languageSystem")}, {"zh-TW", tr("common.languageZh")}, {"en", tr("common.languageEn")}}
			choice(c, tr("common.language"), prefs.Language, languages, false, func(value string) {
				prefs.Language = value
				savePrefs()
				// Model names and environment checks come from the API in the old language.
				if !app.modelLoading {
					app.models = nil
				}
				if !app.checksLoading {
					app.checks = nil
				}
				app.syncPanel()
			}).Width(200)
		})
		ui.Box(c).Height(1).Background(colorLine)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			subheading(c, tr("common.advanced"))
			hint(c, tr("desktop.advancedTip"))
			ui.Box(c).Grow(1)
			on := prefs.Advanced
			ui.Switch(c.Key("advanced"), &on).Label(tr("common.advanced")).OnChange(func() {
				prefs.Advanced = on
				savePrefs()
				app.syncPanel()
			})
		})
		ui.Box(c).Height(1).Background(colorLine)
		app.updatePrefRow(c)
		ui.Box(c).Height(1).Background(colorLine)
		subheading(c, tr("desktop.storage"))
		if app.models == nil && !app.modelLoading && app.modelError == "" && app.api != nil {
			app.loadModels(app.modelProfile)
		}
		models := app.modelCache()
		folderRow(c, "models", tr("desktop.modelsFolder"), tr("desktop.modelsFolderTip"), models, prefs.Models == "", theme,
			func() { app.openPath(models) },
			func() {
				app.pickFolder(tr("desktop.pickModels"), models, func(path string) {
					prefs.Models = path
					savePrefs()
				})
			},
			func() { prefs.Models = ""; savePrefs() })
		if prefs.Models != modelsAtStart {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons["retry"]).Size(16, 16).TextColor(theme.TextMuted)
				muted(c, tr("desktop.restartForModels"))
			})
		}
		folderRow(c, "exports", tr("desktop.exportsFolder"), tr("desktop.exportsFolderTip"), exportsDir(), prefs.Exports == "", theme,
			func() { app.openPath(exportsDir()) },
			func() {
				app.pickFolder(tr("desktop.pickExports"), exportsDir(), func(path string) {
					prefs.Exports = path
					savePrefs()
				})
			},
			func() { prefs.Exports = ""; savePrefs() })
		app.storageView(c)
	})
}

type storageInfo struct {
	Models   int64 `json:"models"`
	Projects int64 `json:"projects"`
	Scratch  int64 `json:"scratch"`
}

// storageView shows what BandScribe takes on disk, with 清除暫存 and a way to
// the models page, where each model can be deleted.
func (app *desktopApp) storageView(c *ui.Context) {
	theme := c.Theme()
	// Sizes change as songs run and models download: refresh while 設定 is open.
	if app.api != nil && !app.storageLoading && (app.storage == nil || time.Since(app.storageAt) > 15*time.Second) {
		app.loadStorage()
	}
	working := app.busy || app.job.active() || app.queueActive != nil || app.preparing != ""
	root, _ := appdata.Root()
	ui.Row(c.Key("storage-used")).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tr("desktop.storageUsed")).Width(110).TextColor(theme.TextMuted)
		hint(c, tr("desktop.storageUsageTip", "path", root)+"\n\n"+tr("desktop.clearScratchTip"))
		usage := "…"
		if info := app.storage; info != nil {
			usage = tr("desktop.storageUsage", "models", modelSize(info.Models), "projects", modelSize(info.Projects), "scratch", modelSize(info.Scratch))
		}
		ui.Text(c, usage).Grow(1).MinWidth(0).FontSize(13)
		iconButton(c, "models", tr("desktop.manageModels"), app.api == nil, func() { app.navigate("models") })
		iconButton(c, "trash", tr("desktop.clearScratch"), working || app.storage == nil || app.storage.Scratch == 0, app.clearScratch)
	})
	if app.storageNotice != "" {
		muted(c, app.storageNotice)
	}
}

func (app *desktopApp) loadStorage() {
	app.storageLoading = true
	app.background(func() {
		result, err := apiJSON[storageInfo](app.ctx, app.api, http.MethodGet, "/api/storage", nil)
		app.update(func() {
			app.storageLoading, app.storageAt = false, time.Now()
			if err == nil {
				app.storage = &result
			}
		})
	})
}

func (app *desktopApp) clearScratch() {
	desktopTask(app, func() (storageInfo, error) {
		return apiJSON[storageInfo](app.ctx, app.api, http.MethodPost, "/api/storage/clear-scratch", nil)
	}, func(result storageInfo) {
		app.storage, app.storageAt, app.storageNotice = &result, time.Now(), tr("desktop.scratchCleared")
	})
}

// modelCache is the folder models download to now, or the one chosen for the next launch.
func (app *desktopApp) modelCache() string {
	if prefs.Models != "" {
		return prefs.Models
	}
	if app.models != nil && app.models.Cache != "" {
		return app.models.Cache
	}
	if env := os.Getenv("BANDSCRIBE_MODEL_CACHE"); env != "" {
		return env
	}
	return tr("desktop.modelsFallback")
}

func folderRow(c *ui.Context, key, name, tip, path string, isDefault bool, theme *ui.Theme, open, change, reset func()) {
	ui.Row(c.Key("folder-" + key)).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, name).Width(110).TextColor(theme.TextMuted)
		hint(c, tip)
		shown := path
		if isDefault {
			shown += tr("desktop.defaultSuffix")
		}
		ui.Text(c, shown).Grow(1).MinWidth(0).TruncateMiddle().FontSize(13)
		iconButton(c, "folder", tr("desktop.openFolder"), false, open)
		iconButton(c, "swap", tr("desktop.changeFolder"), false, change)
		if !isDefault {
			iconButton(c, "reset", tr("desktop.resetFolder"), false, reset)
		}
	})
}
