/**
 * Settings, split where the core splits them.
 *
 * `local.json` is this machine: its port, whether the LAN may use it, how traffic is
 * taken over. `shared.json` is the user: preferences worth carrying to another device.
 * The split is not cosmetic - the first must never sync, because "allow LAN" on a
 * laptop is not a preference a desktop should inherit.
 *
 * Every field saves on change and reverts visibly on failure, because a settings page
 * with a Save button invites the user to lose an edit by switching tabs.
 */

import { useEffect, useState } from 'react'
import { invoke } from '@tauri-apps/api/core'
import type { SettingsView, TakeoverMethod } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Empty, Pill, Section, inputStyle } from '../components/primitives'
import { Phase2Cards } from './SettingsPhase2'
import { MCPPolicyCard, WebDAVSyncCard } from './SettingsPhase2B'

type ThemeChoice = 'system' | 'light' | 'dark'

/** toThemeChoice narrows whatever is stored into the three values the store accepts. */
function toThemeChoice(value: string): ThemeChoice {
  return value === 'light' || value === 'dark' ? value : 'system'
}

export function SettingsPage() {
  const showToast = useUIStore((state) => state.showToast)

  const [settings, setSettings] = useState<SettingsView | null>(null)
  const [draftPort, setDraftPort] = useState('')
  const [saveError, setSaveError] = useState<string | null>(null)
  // The two login preferences live in local.json but are read and written here, by
  // the desktop, not through the core: they are a Windows-only concern and must work
  // even while an older core (which does not know the fields) is the one running.
  const [launch, setLaunch] = useState<{ autoStart: boolean; silentStart: boolean }>({
    autoStart: false,
    silentStart: false,
  })

  useEffect(() => {
    let live = true
    void api
      .settings()
      .then((view) => {
        if (!live) return
        setSettings(view)
        setDraftPort(String(view.local.mixedPort))
      })
      .catch((error: unknown) => {
        if (live) setSaveError(error instanceof Error ? error.message : '读取设置失败')
      })
    return () => {
      live = false
    }
  }, [])

  useEffect(() => {
    if (!inTauri()) return
    void invoke<{ autoStart: boolean; silentStart: boolean }>('get_launch_prefs')
      .then((prefs) => {
        setLaunch(prefs)
        // Reconcile the Run entry to the saved preference on every start: it keeps the
        // command pointing at the installed exe after an upgrade, adds or drops
        // --silent to match, and removes a stale entry when autostart is off.
        void invoke('set_autostart', { enabled: prefs.autoStart, silent: prefs.silentStart }).catch(() => {})
      })
      .catch(() => {})
  }, [])

  if (!settings) {
    return <Empty>{saveError ?? '正在读取设置…'}</Empty>
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <Section
        title="本机设置"
        right={<span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>local.json · 不参与同步</span>}
      >
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(230px, 1fr))', gap: 12 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>混合代理端口</span>
            <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
              <input
                style={{ ...inputStyle, width: 100 }}
                className="tnum"
                value={draftPort}
                onChange={(event) => setDraftPort(event.target.value.replace(/[^0-9]/g, ''))}
              />
              <Button
                small
                disabled={Number(draftPort) === settings.local.mixedPort || !Number(draftPort)}
                onClick={() => {
                  const port = Number(draftPort)
                  if (!port || port < 1024 || port > 65535) {
                    showToast('error', '端口需在 1024-65535 之间')
                    return
                  }
                  void saveLocal({ mixedPort: port }, '已保存端口')
                }}
              >
                应用
              </Button>
              <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>
                当前 {settings.local.mixedPort}；开发默认 17890，避开 7890/7897
              </span>
            </div>
          </div>

          <label style={{ display: 'flex', alignItems: 'flex-start', gap: 6, fontSize: 11.5, cursor: 'pointer' }}>
            <input
              type="checkbox"
              style={{ marginTop: 2 }}
              checked={settings.local.allowLan}
              onChange={(event) => void saveLocal({ allowLan: event.target.checked }, '已保存')}
            />
            <span>
              允许局域网连接
              <span style={{ display: 'block', fontSize: 10, color: 'var(--text-faint)' }}>
                打开后同网段的设备可以使用这台机器的代理端口。
              </span>
            </span>
          </label>

          <label style={{ display: 'flex', alignItems: 'flex-start', gap: 6, fontSize: 11.5, cursor: 'pointer' }}>
            <input
              type="checkbox"
              style={{ marginTop: 2 }}
              checked={settings.local.tunStrictDns}
              onChange={(event) => void saveLocal({ tunStrictDns: event.target.checked }, '已保存')}
            />
            <span>
              TUN 严格 DNS
              <span style={{ display: 'block', fontSize: 10, color: 'var(--text-faint)' }}>
                只允许经代理的 DNS 解析，防止解析泄漏。
              </span>
            </span>
          </label>

          <label style={{ display: 'flex', alignItems: 'flex-start', gap: 6, fontSize: 11.5, cursor: 'pointer' }}>
            <input
              type="checkbox"
              style={{ marginTop: 2 }}
              checked={launch.autoStart}
              onChange={(event) => void toggleAutoStart(event.target.checked)}
            />
            <span>
              开机自动启动
              <span style={{ display: 'block', fontSize: 10, color: 'var(--text-faint)' }}>
                登录 Windows 时自动启动 Vane（写入 HKCU 启动项）。
              </span>
            </span>
          </label>

          <label style={{ display: 'flex', alignItems: 'flex-start', gap: 6, fontSize: 11.5, cursor: 'pointer' }}>
            <input
              type="checkbox"
              style={{ marginTop: 2 }}
              checked={launch.silentStart}
              onChange={(event) => void toggleSilentStart(event.target.checked)}
            />
            <span>
              静默启动（启动时最小化到托盘）
              <span style={{ display: 'block', fontSize: 10, color: 'var(--text-faint)' }}>
                开机自启时直接驻留托盘，不弹出主窗口。
              </span>
            </span>
          </label>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>接管方式</span>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <div style={{ display: 'flex', border: '1px solid var(--border)', borderRadius: 4, overflow: 'hidden' }}>
                {(
                  [
                    { value: 'system-proxy' as TakeoverMethod, label: '系统代理' },
                    { value: 'tun' as TakeoverMethod, label: 'TUN' },
                  ]
                ).map((option) => {
                  const active = settings.local.takeoverMethod === option.value
                  return (
                    <button
                      key={option.value}
                      type="button"
                      onClick={() => void changeMethod(option.value)}
                      style={{
                        padding: '2px 10px',
                        fontSize: 11,
                        cursor: 'pointer',
                        background: active ? 'var(--accent-soft)' : 'transparent',
                        color: active ? 'var(--accent)' : 'var(--text-muted)',
                        border: 'none',
                        borderRight: option.value === 'tun' ? 'none' : '1px solid var(--border)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {option.label}
                    </button>
                  )
                })}
              </div>
              <Pill colour="var(--warn)">TUN 需要 Phase 2 服务</Pill>
            </div>
            <span style={{ fontSize: 10, color: 'var(--text-faint)', lineHeight: 1.5 }}>
              只有 TUN 模式能宣称出口锁定全量生效；系统代理模式下应用仍可绕过代理直连。
            </span>
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>本机主题覆盖</span>
            <select
              value={toThemeChoice(settings.local.themeOverride)}
              onChange={(event) => {
                const value = event.target.value
                void saveLocal({ themeOverride: value === 'system' ? '' : value }, '已保存主题')
                useUIStore.getState().setThemePreference(toThemeChoice(value))
              }}
              style={{ ...inputStyle, padding: '3px 6px', maxWidth: 160 }}
            >
              <option value="system">跟随系统</option>
              <option value="light">浅色</option>
              <option value="dark">深色</option>
            </select>
          </div>
        </div>

        {saveError ? (
          <p style={{ margin: '8px 0 0', fontSize: 11, color: 'var(--danger)' }} className="selectable">
            {saveError}
          </p>
        ) : null}
      </Section>

      <Section
        title="通用偏好"
        right={<span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>shared.json · 跨设备同步</span>}
      >
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 12 }}>
          <NumberField
            label="测速间隔（秒）"
            value={settings.general.speedTestIntervalSec}
            min={5}
            max={3600}
            onCommit={(value) => void saveShared({ speedTestIntervalSec: value }, '已保存')}
          />
          <NumberField
            label="测速并发"
            value={settings.general.speedTestConcurrency}
            min={1}
            max={64}
            onCommit={(value) => void saveShared({ speedTestConcurrency: value }, '已保存')}
          />

          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>日志级别</span>
            <select
              value={settings.general.logLevel}
              onChange={(event) => void saveShared({ logLevel: event.target.value }, '已保存')}
              style={{ ...inputStyle, padding: '3px 6px' }}
            >
              {['debug', 'info', 'warning', 'error'].map((level) => (
                <option key={level} value={level}>
                  {level}
                </option>
              ))}
            </select>
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>主题（跨设备）</span>
            <select
              value={toThemeChoice(settings.general.theme)}
              onChange={(event) => {
                const value = toThemeChoice(event.target.value)
                void saveShared({ theme: value }, '已保存主题')
                useUIStore.getState().setThemePreference(value)
              }}
              style={{ ...inputStyle, padding: '3px 6px' }}
            >
              <option value="system">跟随系统</option>
              <option value="light">浅色</option>
              <option value="dark">深色</option>
            </select>
          </div>
        </div>
      </Section>

      {/* The snapshot exchange and the agent policy are separate cards because they are
          separate permissions: one is where the settings travel, the other is who may
          change them. Both are live rather than placeholders. */}
      <WebDAVSyncCard />
      <MCPPolicyCard />
      <Phase2Cards />
    </div>
  )

  /** inTauri guards the shell-only registry command in a plain browser. */
  function inTauri(): boolean {
    return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
  }

  /**
   * writeAutostart mirrors the login preference into HKCU\...\Run through the
   * desktop shell. The shell owns the registry write; this page owns the local.json
   * preference. Keeping them apart means the pref still saves if the shell is absent.
   */
  async function writeAutostart(enabled: boolean, silent: boolean) {
    if (!inTauri()) return
    try {
      await invoke('set_autostart', { enabled, silent })
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '写入开机启动项失败')
    }
  }

  /** saveLaunch persists the two login preferences to local.json. */
  async function saveLaunch(next: { autoStart: boolean; silentStart: boolean }) {
    if (!inTauri()) {
      setLaunch(next)
      return next
    }
    try {
      const saved = await invoke<{ autoStart: boolean; silentStart: boolean }>('set_launch_prefs', {
        prefs: next,
      })
      setLaunch(saved)
      return saved
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '保存启动偏好失败')
      return launch
    }
  }

  async function toggleAutoStart(next: boolean) {
    const saved = await saveLaunch({ autoStart: next, silentStart: launch.silentStart })
    await writeAutostart(saved.autoStart, saved.silentStart)
    showToast('ok', next ? '已开启开机自启' : '已关闭开机自启')
  }

  async function toggleSilentStart(next: boolean) {
    const saved = await saveLaunch({ autoStart: launch.autoStart, silentStart: next })
    // The --silent flag is part of the Run command line, so rewrite it now if
    // autostart is on; otherwise it applies the next time autostart is turned on.
    if (saved.autoStart) {
      await writeAutostart(true, next)
    }
    showToast('ok', next ? '已开启静默启动' : '已关闭静默启动')
  }

  async function saveLocal(patch: Parameters<typeof api.patchLocal>[0], ok: string) {    setSaveError(null)
    try {
      const next = await api.patchLocal(patch)
      setSettings(next)
      setDraftPort(String(next.local.mixedPort))
      showToast('ok', ok)
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : '保存失败')
      // Re-read, so a failed save leaves the form showing the truth rather than the
      // edit the user just made and the core rejected.
      try {
        const truth = await api.settings()
        setSettings(truth)
        setDraftPort(String(truth.local.mixedPort))
      } catch {
        // The read failed too; the error line above is all that can be said.
      }
    }
  }

  async function saveShared(patch: Parameters<typeof api.patchShared>[0], ok: string) {
    setSaveError(null)
    try {
      setSettings(await api.patchShared(patch))
      showToast('ok', ok)
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : '保存失败')
    }
  }

  /**
   * changeMethod switches how traffic reaches Vane.
   *
   * The method is part of the takeover request, not the local settings patch, so
   * changing it means re-applying the takeover with the new method. The current
   * enabled state is preserved: a user changing the method while it is off should
   * not be silently switched on.
   */
  async function changeMethod(method: TakeoverMethod) {
    setSaveError(null)
    const enabled = useSnapshotStore.getState().snapshot?.takeover.enabled ?? false
    try {
      await api.setTakeover(enabled, method)
      setSettings(await api.settings())
      showToast('ok', '已切换接管方式')
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : '切换接管方式失败')
    }
  }
}

/** NumberField is a number that saves on blur or Enter, not on every keystroke. */
function NumberField({
  label,
  value,
  min,
  max,
  onCommit,
}: {
  label: string
  value: number
  min: number
  max: number
  onCommit: (value: number) => void
}) {
  const [draft, setDraft] = useState(String(value))

  useEffect(() => {
    setDraft(String(value))
  }, [value])

  const commit = () => {
    const parsed = Number(draft)
    if (!Number.isFinite(parsed)) {
      setDraft(String(value))
      return
    }
    const clamped = Math.min(max, Math.max(min, Math.round(parsed)))
    setDraft(String(clamped))
    if (clamped !== value) onCommit(clamped)
  }

  return (
    <label style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
      <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>{label}</span>
      <input
        style={{ ...inputStyle, width: 110 }}
        className="tnum"
        value={draft}
        onChange={(event) => setDraft(event.target.value.replace(/[^0-9]/g, ''))}
        onBlur={commit}
        onKeyDown={(event) => {
          if (event.key === 'Enter') commit()
        }}
      />
      <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>
        {min} – {max}
      </span>
    </label>
  )
}
