package main

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"log"
	"path/filepath"
	"time"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/nsdesk"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"rsc.io/qr"
)

const companionEnabledKey = "iphone_companion_enabled"

type companionHost interface {
	Invite([]string) (string, error)
	Devices() []companion.Device
	Revoke(string) error
	Broadcast(companion.Event)
	Close() error
}

type desktopCompanion struct {
	enabled       bool
	host          companionHost
	cancel        context.CancelFunc
	stopDiscovery func()
	selections    map[string][]companion.Reference
	invite        string
	inviteQR      *ui.Bitmap
	inviteSize    float32
	inviteExpires time.Time
	inviteDevices map[string]bool
	confirmRevoke string
	message       string
	failure       string
}

func (a *desktop) startCompanion() {
	c := &a.companion
	if !c.enabled || c.host != nil {
		return
	}
	companion.SetLogger(companionLog)
	companionLog("start requested")
	scope := nsdesk.ApplicationScope()
	if scope == nil {
		companionLog("start failed: application scope unavailable")
		c.failure = "连接服务无法启动，请重试"
		return
	}
	backend, cancel := a.newCompanionBackend(scope, nsdesk.ApplicationContext())
	host, err := companion.NewHost(filepath.Join(a.store.Dir, "companion"), backend)
	if err == nil {
		err = host.Start(fmt.Sprintf(":%d", companion.DefaultPort))
	}
	if err != nil {
		cancel()
		if host != nil {
			_ = host.Close()
		}
		companionLog("start failed err=%s", companion.ErrorReason(err))
		c.failure = "连接服务无法启动，请重试"
		return
	}
	c.host, c.cancel = host, cancel
	c.failure = ""
	c.selections = make(map[string][]companion.Reference)
	for id, e := range a.editors {
		c.selections[id] = companionSelection(e).References
	}
	c.stopDiscovery, err = companion.Advertise(companion.DefaultPort)
	if err != nil {
		companionLog("discovery advertisement failed err=%s", companion.ErrorReason(err))
	}
	companionLog("start complete")
}

func companionLog(format string, args ...any) {
	log.Printf("[companion] "+format, args...)
}

func (a *desktop) newCompanionBackend(scope *core.Scope, parent context.Context) (*companionBackend, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &companionBackend{
		app: a, ctx: ctx, post: scope.Post, thumbSlot: make(chan struct{}, 2),
		dispatch: func(runs []NativeRun) { a.dispatchQueuedGeneration(runs, nil) },
	}, cancel
}

func (a *desktop) stopCompanion() {
	c := &a.companion
	if c.host != nil {
		companionLog("stop requested")
	}
	c.clearInvite()
	c.confirmRevoke, c.message = "", ""
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	if c.stopDiscovery != nil {
		c.stopDiscovery()
		c.stopDiscovery = nil
	}
	if c.host != nil {
		if err := c.host.Close(); err != nil {
			companionLog("stop failed err=%s", companion.ErrorReason(err))
		}
		c.host = nil
	}
	clear(c.selections)
}

func (a *desktop) setCompanionEnabled(enabled bool) {
	companionLog("set enabled=%t", enabled)
	c := &a.companion
	if _, err := a.store.DB.Exec("INSERT OR REPLACE INTO native_meta VALUES(?,?)", companionEnabledKey, enabled); err != nil {
		c.failure = "连接设置未保存"
		return
	}
	c.enabled, c.failure = enabled, ""
	if enabled {
		a.startCompanion()
		if c.host != nil {
			c.newInvite()
		}
	} else {
		a.stopCompanion()
	}
}

func (c *desktopCompanion) clearInvite() {
	c.invite, c.inviteQR, c.inviteDevices = "", nil, nil
	c.inviteExpires = time.Time{}
}

func (c *desktopCompanion) newInvite() {
	c.clearInvite()
	c.failure, c.message = "", ""
	devices := make(map[string]bool)
	for _, d := range c.host.Devices() {
		devices[d.ID] = true
	}
	// The transport keeps each single-use invitation for five minutes.
	expires := time.Now().Add(5 * time.Minute)
	link, err := c.host.Invite(nil)
	if err != nil {
		c.failure = "无法创建配对链接，请检查电脑的网络连接"
		return
	}
	code, err := qr.Encode(link, qr.M)
	if err != nil {
		c.failure = "无法显示配对二维码"
		return
	}
	code.Scale = max(2, 244/(code.Size+8))
	im, err := png.Decode(bytes.NewReader(code.PNG()))
	if err != nil {
		c.failure = "无法显示配对二维码"
		return
	}
	c.invite, c.inviteQR, c.inviteSize = link, ui.NewBitmap(im).Pixelated(), float32(im.Bounds().Dx())
	c.inviteDevices, c.inviteExpires = devices, expires
}

func (c *desktopCompanion) syncInvite(devices []companion.Device) {
	if c.invite == "" {
		return
	}
	for _, d := range devices {
		if !c.inviteDevices[d.ID] {
			c.clearInvite()
			c.message = "设备已配对"
			return
		}
	}
	if !time.Now().Before(c.inviteExpires) {
		c.clearInvite()
		c.message = "配对链接已过期"
	}
}

func (a *desktop) companionSettings(c *ui.Context) {
	state := &a.companion
	settingsGroup(c, "连接 iPhone", func() {
		settingsRow(c, "允许 iPhone 连接", "smartphone", func() {
			if state.host != nil {
				settingsStatus(c, "可连接", settingsReady)
			}
			if state.enabled && state.host == nil {
				settingsButton(c, "重试连接", a.startCompanion)
			}
			enabled := state.enabled
			sw := flatSwitch(c, &enabled, "允许 iPhone 连接")
			if commandHint(c, sw, "允许配对设备访问画布并发起生成").Changed() && a.store != nil {
				a.setCompanionEnabled(enabled)
			}
		})
		host := state.host
		if host != nil {
			devices := host.Devices()
			state.syncInvite(devices)
			// Refresh device additions and QR expiration only while this section is rendered.
			c.After(time.Second)
			settingsRow(c, "配对", "link", func() {
				label := "配对新设备"
				if state.inviteQR != nil {
					label = "刷新配对码"
				}
				settingsButton(c, label, state.newInvite)
				if state.inviteQR != nil {
					iconButton(c, "copy", "复制配对链接", func() {
						if time.Now().Before(state.inviteExpires) {
							c.DesktopScope().SetClipboard(state.invite)
							state.message = "已复制配对链接"
						}
					})
				}
			})
			if state.inviteQR != nil {
				ui.Row(c.Key("companion-qr")).FillWidth().MinHeight(state.inviteSize + 16).Justify(ui.Center).AlignItems(ui.Center).
					Background(c.Theme().Background).Children(func() {
					ui.Image(c, state.inviteQR).Size(state.inviteSize, state.inviteSize).Label("iPhone 配对二维码")
				})
			}
			if len(devices) == 0 {
				settingsMessage(c, "尚无已配对设备", settingsNeutral)
			}
			for _, device := range devices {
				ui.Column(c.Key(device.ID)).FillWidth().Children(func() {
					settingsRow(c, device.Name, "smartphone", func() {
						if state.confirmRevoke == device.ID {
							settingsButton(c, "取消", func() { state.confirmRevoke = "" })
							settingsButton(c, "确认撤销", func() {
								state.failure, state.message = "", ""
								if err := host.Revoke(device.ID); err != nil {
									state.failure = "未能撤销此设备，请重试"
									return
								}
								state.confirmRevoke, state.message = "", "已撤销设备"
							})
						} else {
							iconButton(c, "unlink", "撤销设备 "+device.Name, func() { state.confirmRevoke = device.ID })
						}
					})
					if state.confirmRevoke == device.ID {
						settingsMessage(c, "撤销后，该设备需要重新配对。", settingsWarning)
					}
				})
			}
		}
		settingsMessage(c, state.message, settingsNeutral)
		settingsMessage(c, state.failure, settingsError)
	})
}
