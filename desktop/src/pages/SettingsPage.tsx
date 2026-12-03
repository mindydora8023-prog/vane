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
import type { SettingsView, TakeoverMethod } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Empty, Pill, Section, inputStyle } from '../components/primitives'
import { Phase2Cards } from './SettingsPhase2'

type ThemeChoice = 'system' | 'light' | 'dark'

/** toThemeChoice narrows whatever is stored into the three values the store accepts. */
function toThemeChoice(value: string): ThemeChoice {
  return value === 'light' || value === 'dark' ? value : 'system'
}

export function SettingsPage() {
  const sync = useSnapshotStore((state) => state.snapshot?.sync)
  const showToast = useUIStore((state) => state.showToast)

  const [settings, setSettings] = useState<SettingsView | null>(null)
  const [draftPort, setDraftPort] = useState('')
  const [saveError, setSaveError] = useState<string | null>(null)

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

      <Section
        title="WebDAV 同步"
        right={<Pill colour="var(--text-faint)">Phase 2</Pill>}
      >        <div style={{ display: 'flex', flexDirection: 'column', gap: 5, fontSize: 11.5 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ color: 'var(--text-muted)' }}>状态</span>
            <span>{sync?.configured ? sync.status || '已配置' : '未配置'}</span>
            {sync?.configured && sync.lastSyncAt > 0 ? (
              <span className="tnum" style={{ color: 'var(--text-faint)', fontSize: 10.5 }}>
                上次同步 {new Date(sync.lastSyncAt).toLocaleString('zh-CN')}
              </span>
            ) : null}
            {sync?.canUndo ? <Pill colour="var(--warn)">可撤销同步</Pill> : null}
          </div>
          {sync?.lastMessage ? (
            <span style={{ color: 'var(--text-faint)', fontSize: 10.5 }} className="selectable">
              {sync.lastMessage}
            </span>
          ) : null}
          <span style={{ color: 'var(--text-faint)', fontSize: 10.5, lineHeight: 1.55 }}>
            加密单文件快照同步（content_hash / base_hash、30 秒防抖、两选一冲突处理）在 Phase 2 实装。
            {sync?.conflict
              ? ` 当前存在冲突：${sync.conflict.remoteDevice} · ${new Date(sync.conflict.remoteTime).toLocaleString('zh-CN')}`
              : ''}
          </span>
        </div>
      </Section>
      <Phase2Cards />
    </div>
  )

  async function saveLocal(patch: Parameters<typeof api.patchLocal>[0], ok: string) {
    setSaveError(null)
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
