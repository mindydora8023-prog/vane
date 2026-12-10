/**
 * Settings: borderless 184px category rail + OrbStack/macOS grouped row panels.
 */

import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { invoke } from '@tauri-apps/api/core'
import {
  Bot,
  Cloud,
  Keyboard,
  Monitor,
  Moon,
  Network,
  RefreshCw,
  Shield,
  SlidersHorizontal,
  Sun,
  X,
} from 'lucide-react'
import type { SettingsView, TakeoverMethod } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import {
  AffixedInput,
  Button,
  Empty,
  EmptyState,
  Pill,
  SegmentedControl,
  SettingGroup,
  SettingRow,
  Switch,
  formatRelativeTime,
} from '../components/primitives'
import { Phase2Cards } from './SettingsSystemCards'
import { MCPPolicyCard, WebDAVSyncCard } from './SettingsSyncMcpCards'

interface HotkeyBindings {
  toggleTakeover: string
  cycleMode: string
  toggleWindow: string
  openCommandPalette: string
}

interface HotkeyStatus {
  bindings: HotkeyBindings
  errors: Record<string, string>
}

const DEFAULT_HOTKEYS: HotkeyBindings = {
  toggleTakeover: '',
  cycleMode: '',
  toggleWindow: '',
  openCommandPalette: '',
}

const RECOMMENDED_HOTKEYS: HotkeyBindings = {
  toggleTakeover: 'Ctrl+Alt+T',
  cycleMode: 'Ctrl+Alt+M',
  toggleWindow: 'Ctrl+Alt+V',
  openCommandPalette: 'Ctrl+Alt+K',
}

function keyFromKeyboardEvent(event: KeyboardEvent): string | null {
  const mods: string[] = []
  if (event.ctrlKey) mods.push('Ctrl')
  if (event.altKey) mods.push('Alt')
  if (event.shiftKey) mods.push('Shift')
  if (event.metaKey) mods.push('Win')
  if (mods.length === 0) return null

  const code = event.code
  const ignored = ['ControlLeft', 'ControlRight', 'AltLeft', 'AltRight', 'ShiftLeft', 'ShiftRight', 'MetaLeft', 'MetaRight']
  if (ignored.includes(code)) return null

  let key = ''
  if (/^Key([A-Z])$/.test(code)) key = code.slice(3)
  else if (/^Digit([0-9])$/.test(code)) key = code.slice(5)
  else if (/^F([1-9]|1[0-2])$/.test(code)) key = code
  else if (code === 'Space') key = 'Space'
  else if (code.startsWith('Arrow')) key = code.slice(5)
  else if (['Tab', 'Enter', 'Insert', 'Delete', 'Home', 'End', 'PageUp', 'PageDown', 'Minus', 'Equal', 'BracketLeft', 'BracketRight', 'Backslash', 'Semicolon', 'Quote', 'Comma', 'Period', 'Slash', 'Backquote'].includes(code)) {
    key = code
  }
  if (!key) return null
  return [...mods, key].join('+')
}

type ThemeChoice = 'system' | 'light' | 'dark'
type SettingsCategory = 'proxy' | 'general' | 'network' | 'sync' | 'mcp'

const CATEGORIES: { value: SettingsCategory; label: string; icon: ReactNode }[] = [
  { value: 'proxy', label: '代理与接管', icon: <Shield size={15} /> },
  { value: 'general', label: '常规与外观', icon: <SlidersHorizontal size={15} /> },
  { value: 'network', label: '网络与系统服务', icon: <Network size={15} /> },
  { value: 'sync', label: '云同步', icon: <Cloud size={15} /> },
  { value: 'mcp', label: 'MCP 权限', icon: <Bot size={15} /> },
]

function toThemeChoice(value: string): ThemeChoice {
  return value === 'light' || value === 'dark' ? value : 'system'
}

export function SettingsPage() {
  const showToast = useUIStore((state) => state.showToast)
  const themePreference = useUIStore((state) => state.themePreference)
  const category = useUIStore((state) => state.settingsCategory)
  const setCategory = useUIStore((state) => state.setSettingsCategory)
  const liveMethod = useSnapshotStore((state) => state.snapshot?.takeover.method)
  const serviceReady = useSnapshotStore((state) => state.snapshot?.service?.pipeReady ?? false)
  const serviceInstalled = useSnapshotStore((state) => state.snapshot?.service?.installed ?? false)
  const engineRunning = useSnapshotStore((state) => state.snapshot?.takeover.engineRunning ?? false)
  const ruleAssets = useSnapshotStore((state) => state.snapshot?.ruleAssets)
  const pendingMcp = useSnapshotStore((state) => state.snapshot?.mcpApprovals?.length ?? 0)
  const hasConflict = useSnapshotStore((state) => Boolean(state.snapshot?.sync?.conflict))

  const [settings, setSettings] = useState<SettingsView | null>(null)
  const [draftPort, setDraftPort] = useState('')
  const [saveError, setSaveError] = useState<string | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const [launch, setLaunch] = useState<{ autoStart: boolean; silentStart: boolean }>({
    autoStart: false,
    silentStart: false,
  })
  const [hotkeys, setHotkeys] = useState<HotkeyBindings>(DEFAULT_HOTKEYS)
  const [hotkeyErrors, setHotkeyErrors] = useState<Record<string, string>>({})
  const [recordingKey, setRecordingKey] = useState<keyof HotkeyBindings | null>(null)

  const loadSettings = useCallback(async () => {
    setSaveError(null)
    try {
      const view = await api.settings()
      setSettings(view)
      setDraftPort(String(view.local.mixedPort))
    } catch (error: unknown) {
      setSaveError(error instanceof Error ? error.message : '读取设置失败')
    }
  }, [])

  useEffect(() => {
    void loadSettings()
  }, [loadSettings])

  useEffect(() => {
    if (!inTauri()) return
    void invoke<{ autoStart: boolean; silentStart: boolean }>('get_launch_prefs')
      .then(setLaunch)
      .catch(() => {})
    void invoke<HotkeyBindings>('get_hotkeys')
      .then(setHotkeys)
      .catch(() => {})
  }, [])

  useEffect(() => {
    if (!recordingKey) return
    const onKey = (event: KeyboardEvent) => {
      event.preventDefault()
      event.stopPropagation()
      if (event.key === 'Escape') {
        setRecordingKey(null)
        return
      }
      if (event.key === 'Backspace' || event.key === 'Delete') {
        const next = { ...hotkeys, [recordingKey]: '' }
        setRecordingKey(null)
        void commitHotkeys(next)
        return
      }
      const combo = keyFromKeyboardEvent(event)
      if (!combo) return
      const next = { ...hotkeys, [recordingKey]: combo }
      setRecordingKey(null)
      void commitHotkeys(next)
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [recordingKey, hotkeys])

  if (!settings) {
    return saveError ? (
      <div className="v-surface">
        <EmptyState
          icon={<SlidersHorizontal size={18} />}
          title="读取设置失败"
          description={saveError}
          action={
            <Button small variant="primary" onClick={() => void loadSettings()}>
              <RefreshCw size={12} />
              重试
            </Button>
          }
        />
      </div>
    ) : (
      <Empty>正在读取设置…</Empty>
    )
  }

  const currentLocalTheme = themePreference
  const currentSharedTheme = toThemeChoice(settings.general.theme)
  const effectiveMethod = liveMethod ?? settings.local.takeoverMethod
  const parsedPort = Number(draftPort)
  const portError =
    draftPort.trim() === ''
      ? '请输入代理端口（1024–65535）'
      : !Number.isInteger(parsedPort) || parsedPort < 1024 || parsedPort > 65535
        ? '端口需在 1024–65535 之间'
        : null

  return (
    <div style={{ display: 'grid', gridTemplateColumns: '184px 1fr', gap: 22, alignItems: 'start' }}>
      {/* Borderless Left Category Rail (sticky while scrolling right content) */}
      <aside
        style={{
          position: 'sticky',
          top: 0,
          alignSelf: 'start',
          display: 'flex',
          flexDirection: 'column',
          gap: 2,
          paddingTop: 2,
        }}
      >
        {CATEGORIES.map((item) => {
          const active = category === item.value
          const dot =
            (item.value === 'sync' && hasConflict) ||
            (item.value === 'mcp' && pendingMcp > 0)
          return (
            <button
              key={item.value}
              type="button"
              onClick={() => setCategory(item.value)}
              className={`v-nav-item ${active ? 'v-nav-item-active' : ''}`}
            >
              <span style={{ display: 'inline-flex', opacity: active ? 1 : 0.78 }}>{item.icon}</span>
              <span className="v-text-cap" style={{ flex: 1 }}>{item.label}</span>
              {dot ? (
                <span
                  style={{
                    width: 6,
                    height: 6,
                    borderRadius: '50%',
                    background: 'var(--warn)',
                  }}
                />
              ) : null}
            </button>
          )
        })}
      </aside>

      {/* Right Content Area */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 20, minWidth: 0, maxWidth: 860 }}>
        {saveError ? (
          <div
            className="selectable"
            style={{
              padding: '9px 14px',
              borderRadius: 10,
              background: 'var(--danger-soft)',
              border: '1px solid color-mix(in srgb, var(--danger) 30%, transparent)',
              color: 'var(--danger)',
              fontSize: 12.5,
            }}
          >
            {saveError}
          </div>
        ) : null}

        {category === 'proxy' ? (
          <>
            <SettingGroup
              title="代理入口与接管"
              subtitle="控制流量如何接入 Vane（所有选项仅作用于当前设备）"
              right={<Pill>仅本机</Pill>}
            >
              <SettingRow
                label="本地混合代理端口"
                hint={
                  portError ? (
                    <span style={{ color: 'var(--danger)' }}>{portError}</span>
                  ) : (
                    `默认 17890 以避开常见端口冲突`
                  )
                }
              >
                <AffixedInput
                  small
                  prefix="127.0.0.1:"
                  containerStyle={{ width: 162 }}
                  inputClassName="mono"
                  error={Boolean(portError)}
                  value={draftPort}
                  onChange={(event) => setDraftPort(event.target.value.replace(/[^0-9]/g, ''))}
                />
                <Button
                  small
                  variant="primary"
                  loading={busy === 'port'}
                  disabled={Boolean(portError) || Number(draftPort) === settings.local.mixedPort || !Number(draftPort) || busy !== null}
                  onClick={() => {
                    const port = Number(draftPort)
                    if (!port || port < 1024 || port > 65535) return
                    void saveLocal('port', { mixedPort: port }, '已保存代理端口')
                  }}
                >
                  应用
                </Button>
              </SettingRow>

              <SettingRow
                label="流量接管方式"
                badge={
                  serviceReady ? (
                    <Pill colour="var(--ok)">TUN 服务就绪</Pill>
                  ) : serviceInstalled ? (
                    <Pill colour="var(--warn)">TUN 服务未运行</Pill>
                  ) : (
                    <Pill colour="var(--text-faint)">需安装 TUN 服务</Pill>
                  )
                }
                hint="只有 TUN 模式可强制全局防泄漏，系统代理模式下部分应用可绕过"
              >
                <SegmentedControl
                  small
                  value={effectiveMethod}
                  disabled={busy !== null}
                  options={[
                    { value: 'system-proxy', label: '系统代理' },
                    { value: 'tun', label: 'TUN 虚拟网卡' },
                  ]}
                  onChange={(method) => void changeMethod(method)}
                />
              </SettingRow>

              <SettingRow
                label="允许局域网设备连接"
                hint="同网段内的其他设备可通过本机 IP 与混合端口使用代理"
              >
                <Switch
                  checked={settings.local.allowLan}
                  disabled={busy !== null}
                  ariaLabel="允许局域网设备连接"
                  onChange={(next) => void saveLocal('allowLan', { allowLan: next }, '已保存')}
                />
              </SettingRow>

              <SettingRow
                label="TUN 严格 DNS"
                badge={effectiveMethod !== 'tun' ? <Pill colour="var(--text-faint)">仅 TUN 生效</Pill> : undefined}
                hint={
                  effectiveMethod === 'tun'
                    ? '仅允许经代理通道解析 DNS，防止本地 DNS 泄漏'
                    : '当前为系统代理模式，切换为 TUN 虚拟网卡后生效（仅允许经代理通道解析 DNS）'
                }
              >
                <div style={{ opacity: effectiveMethod === 'tun' ? 1 : 0.55 }}>
                  <Switch
                    checked={settings.local.tunStrictDns}
                    disabled={busy !== null}
                    ariaLabel="TUN 严格 DNS"
                    onChange={(next) => void saveLocal('tunStrictDns', { tunStrictDns: next }, '已保存')}
                  />
                </div>
              </SettingRow>

              <SettingRow
                label="清理 DNS 与 FakeIP 缓存"
                hint="清空内核 FakeIP 映射与 DNS 解析缓存，不断开现有连接，新请求按新规则重新解析"
              >
                <Button
                  small
                  loading={busy === 'flushCache'}
                  disabled={!engineRunning || busy !== null}
                  onClick={() => void flushCache()}
                >
                  立即清理
                </Button>
              </SettingRow>
            </SettingGroup>

            <SettingGroup title="启动与托盘" right={<Pill>仅本机</Pill>}>
              <SettingRow
                label="开机自动启动"
                hint="登录 Windows 时自动启动 Vane（写入当前用户启动项）"
              >
                <Switch
                  checked={launch.autoStart}
                  disabled={busy !== null}
                  ariaLabel="开机自动启动"
                  onChange={(next) => void toggleAutoStart(next)}
                />
              </SettingRow>

              <SettingRow
                label="静默启动到托盘"
                hint="开机自启时直接驻留系统托盘，不主动弹出主窗口"
              >
                <Switch
                  checked={launch.silentStart}
                  disabled={busy !== null}
                  ariaLabel="静默启动到托盘"
                  onChange={(next) => void toggleSilentStart(next)}
                />
              </SettingRow>
            </SettingGroup>

            <SettingGroup
              title="全局系统热键"
              subtitle="无需切出游戏或 IDE，直接用系统级快捷键开关代理或切模式（默认空置不冲突）"
              right={
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <Pill>仅本机</Pill>
                  <Button
                    small
                    disabled={!inTauri() || busy === 'hotkeys'}
                    onClick={() => void commitHotkeys(RECOMMENDED_HOTKEYS)}
                  >
                    <Keyboard size={12} />
                    填入推荐快捷键
                  </Button>
                </div>
              }
            >
              {(
                [
                  { key: 'toggleTakeover', label: '开关流量接管', hint: '一键开启或停止系统代理 / TUN 接管' },
                  { key: 'cycleMode', label: '切换代理模式', hint: '按 规则 → 全局 → 直连 顺序循环切换' },
                  { key: 'toggleWindow', label: '唤起 / 隐藏主窗口', hint: '快速显示或收起到托盘' },
                  { key: 'openCommandPalette', label: '打开全局命令面板', hint: '直接唤起主窗口并打开 Ctrl+K 面板' },
                ] as const
              ).map((item) => {
                const val = hotkeys[item.key]
                const rec = recordingKey === item.key
                const err = hotkeyErrors[item.key]
                return (
                  <SettingRow
                    key={item.key}
                    label={item.label}
                    hint={err ? <span style={{ color: 'var(--danger)' }}>{err}</span> : item.hint}
                  >
                    <button
                      type="button"
                      disabled={!inTauri() || busy === 'hotkeys'}
                      onClick={() => setRecordingKey(rec ? null : item.key)}
                      className={`v-btn v-btn-sm ${val && !rec ? 'mono' : ''} ${rec ? 'v-btn-primary' : 'v-btn-default'}`}
                      style={{
                        minWidth: 146,
                        justifyContent: 'center',
                        color: !val && !rec ? 'var(--text-muted)' : undefined,
                      }}
                      title={rec ? '按下组合键（如 Ctrl+Alt+T），Esc 取消' : '点击录制全局快捷键'}
                    >
                      <span className="v-text-cap">{rec ? '请按下组合键…' : val || '未设置 · 点击录制'}</span>
                    </button>
                    <span style={{ width: 28, height: 28, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', flex: 'none' }}>
                      {val ? (
                        <Button
                          small
                          iconOnly
                          variant="ghost"
                          title="清除此快捷键"
                          disabled={busy === 'hotkeys'}
                          onClick={() => void commitHotkeys({ ...hotkeys, [item.key]: '' })}
                        >
                          <X size={13} />
                        </Button>
                      ) : null}
                    </span>
                  </SettingRow>
                )
              })}
            </SettingGroup>
          </>
        ) : null}

        {category === 'general' ? (
          <>
            <SettingGroup
              title="外观主题"
              subtitle="切换深色或浅色界面，本机覆盖优先于跨设备默认主题"
              right={<Pill>本机覆盖</Pill>}
            >
              <div style={{ padding: '14px 16px', borderBottom: '1px solid var(--border)' }}>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: 10 }}>
                  {[
                    { value: 'system' as ThemeChoice, label: '跟随系统', desc: '自动匹配 Windows 外观', icon: <Monitor size={15} /> },
                    { value: 'dark' as ThemeChoice, label: '深色模式', desc: '极夜中性炭黑，适合长时专注', icon: <Moon size={15} /> },
                    { value: 'light' as ThemeChoice, label: '浅色模式', desc: '极净纸白日间清晰界面', icon: <Sun size={15} /> },
                  ].map((opt) => {
                    const active = currentLocalTheme === opt.value
                    return (
                      <button
                        key={opt.value}
                        type="button"
                        disabled={busy !== null}
                        onClick={() => {
                          const prevTheme = themePreference
                          useUIStore.getState().setThemePreference(opt.value)
                          void saveLocal(
                            'theme',
                            { themeOverride: opt.value === 'system' ? '' : opt.value },
                            '已保存本机主题',
                          ).then((ok) => {
                            if (!ok) useUIStore.getState().setThemePreference(prevTheme)
                          })
                        }}
                        className={`v-row ${active ? 'v-row-active' : 'v-hover-raised'}`}
                        style={{
                          display: 'flex',
                          flexDirection: 'column',
                          alignItems: 'flex-start',
                          gap: 5,
                          padding: '11px 13px',
                          borderRadius: 10,
                          textAlign: 'left',
                          cursor: 'pointer',
                          border: `1px solid ${active ? 'color-mix(in srgb, var(--accent) 45%, transparent)' : 'var(--border)'}`,
                        }}
                      >
                        <span style={{ color: active ? 'var(--accent)' : 'var(--text-muted)' }}>{opt.icon}</span>
                        <span style={{ fontSize: 13, fontWeight: 600, color: active ? 'var(--accent)' : 'var(--text)' }}>
                          {opt.label}
                        </span>
                        <span style={{ fontSize: 11, color: 'var(--text-faint)' }}>{opt.desc}</span>
                      </button>
                    )
                  })}
                </div>
              </div>

              <SettingRow
                label="跨设备默认主题"
                badge={<Pill colour="var(--accent)">跨设备同步</Pill>}
                hint="新设备首次同步后使用的默认外观"
              >
                <SegmentedControl
                  small
                  value={currentSharedTheme}
                  options={[
                    { value: 'system', label: '跟随系统' },
                    { value: 'light', label: '浅色' },
                    { value: 'dark', label: '深色' },
                  ]}
                  onChange={(value) => {
                    const prevTheme = themePreference
                    const applyLocally = !settings.local.themeOverride
                    if (applyLocally) {
                      useUIStore.getState().setThemePreference(value)
                    }
                    void saveShared({ theme: value }, '已保存跨设备主题').then((ok) => {
                      if (!ok && applyLocally) {
                        useUIStore.getState().setThemePreference(prevTheme)
                      }
                    })
                  }}
                />
              </SettingRow>
            </SettingGroup>

            <SettingGroup
              title="测速与日志偏好"
              subtitle="这些偏好会随加密同步跟随你的账号"
              right={<Pill colour="var(--accent)">跨设备同步</Pill>}
            >
              <NumberSettingRow
                label="自动测速间隔"
                suffix="秒"
                value={settings.general.speedTestIntervalSec}
                min={5}
                max={3600}
                onCommit={(value) => saveShared({ speedTestIntervalSec: value }, '已保存测速间隔')}
              />
              <NumberSettingRow
                label="测速并发数"
                suffix="并发"
                value={settings.general.speedTestConcurrency}
                min={1}
                max={64}
                onCommit={(value) => saveShared({ speedTestConcurrency: value }, '已保存测速并发')}
              />
              <SettingRow label="核心日志级别" hint="问题排查时可临时切换为 debug">
                <SegmentedControl
                  small
                  value={settings.general.logLevel}
                  options={[
                    { value: 'debug', label: 'debug' },
                    { value: 'info', label: 'info' },
                    { value: 'warning', label: 'warning' },
                    { value: 'error', label: 'error' },
                  ]}
                  onChange={(value) => void saveShared({ logLevel: value }, '已保存日志级别')}
                />
              </SettingRow>
              <SettingRow
                label="异常出口自动避险"
                hint="自动验证活跃节点实测出口，避开送中（CN）或名称伪装节点，CDN / Anycast 节点可选仅避送中"
              >
                <SegmentedControl
                  small
                  value={settings.general.autoAvoidBadExit || 'strict'}
                  options={[
                    { value: 'strict', label: '全部避险' },
                    { value: 'cn-only', label: '仅避送中' },
                    { value: 'off', label: '关闭' },
                  ]}
                  onChange={(value) => void saveShared({ autoAvoidBadExit: value }, '已保存出口避险策略')}
                />
              </SettingRow>
            </SettingGroup>

            <SettingGroup
              title="内置规则数据（.mrs / GeoIP）"
              subtitle="从 MetaCubeX 官方仓库增量更新路由规则库与国家库，离线保留内置兜底副本"
              right={
                ruleAssets?.updating || busy === 'updateAssets' ? (
                  <Pill colour="var(--accent)">更新中</Pill>
                ) : ruleAssets?.lastError ? (
                  <Pill colour="var(--warn)">上次更新异常</Pill>
                ) : (ruleAssets?.overrideCount ?? 0) > 0 ? (
                  <Pill colour="var(--ok)">
                    已在线更新 {ruleAssets?.overrideCount}/{ruleAssets?.totalCount}
                  </Pill>
                ) : (
                  <Pill colour="var(--text-faint)">内置版本</Pill>
                )
              }
            >
              <SettingRow
                label="每周自动静默更新规则库"
                hint="仅在接管运行中、网络空闲且未测带宽时后台检查"
              >
                <Switch
                  checked={settings.general.autoUpdateAssets}
                  disabled={busy !== null}
                  ariaLabel="每周自动静默更新规则库"
                  onChange={(next) => void saveShared({ autoUpdateAssets: next }, '已保存规则库更新策略')}
                />
              </SettingRow>
              <SettingRow
                label="手动检查更新"
                hint={
                  ruleAssets?.lastError ? (
                    <span className="selectable" style={{ color: 'var(--warn)' }}>
                      上次异常：{ruleAssets.lastError}
                      {(ruleAssets.overrideCount ?? 0) > 0
                        ? `（当前已缓存 ${ruleAssets.overrideCount}/${ruleAssets.totalCount} 项，仍正常生效）`
                        : ''}
                    </span>
                  ) : ruleAssets?.lastUpdatedAt ? (
                    `上次更新：${formatRelativeTime(ruleAssets.lastUpdatedAt)}${ruleAssets.lastCheckedAt ? ` · 上次检查：${formatRelativeTime(ruleAssets.lastCheckedAt)}` : ''}`
                  ) : ruleAssets?.lastCheckedAt ? (
                    `上次检查：${formatRelativeTime(ruleAssets.lastCheckedAt)}（已是最新）`
                  ) : (
                    '尚未在线检查过更新'
                  )
                }
              >
                <Button
                  small
                  variant="primary"
                  loading={Boolean(ruleAssets?.updating) || busy === 'updateAssets'}
                  disabled={busy !== null}
                  onClick={() => void updateAssetsNow()}
                >
                  <RefreshCw size={12} />
                  立即更新
                </Button>
              </SettingRow>
            </SettingGroup>
          </>
        ) : null}

        {category === 'network' ? <Phase2Cards /> : null}
        {category === 'sync' ? <WebDAVSyncCard /> : null}
        {category === 'mcp' ? <MCPPolicyCard /> : null}
      </div>
    </div>
  )

  function inTauri(): boolean {
    return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
  }

  async function commitHotkeys(next: HotkeyBindings) {
    if (!inTauri()) return
    setBusy('hotkeys')
    try {
      const status = await invoke<HotkeyStatus>('set_hotkeys', { bindings: next })
      setHotkeys(status.bindings)
      setHotkeyErrors(status.errors ?? {})
      const errCount = Object.keys(status.errors ?? {}).length
      if (errCount > 0) {
        showToast('error', `有 ${errCount} 项快捷键注册失败，请更换未被占用的组合`)
      } else {
        showToast('ok', '全局系统热键已更新')
      }
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '保存全局热键失败')
    } finally {
      setBusy(null)
    }
  }

  async function writeAutostart(enabled: boolean, silent: boolean): Promise<boolean> {
    if (!inTauri()) return true
    try {
      await invoke('set_autostart', { enabled, silent })
      return true
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '写入开机启动项失败')
      return false
    }
  }

  async function saveLaunch(next: { autoStart: boolean; silentStart: boolean }): Promise<{ ok: boolean; prefs: { autoStart: boolean; silentStart: boolean } }> {
    if (!inTauri()) {
      setLaunch(next)
      return { ok: true, prefs: next }
    }
    try {
      const saved = await invoke<{ autoStart: boolean; silentStart: boolean }>('set_launch_prefs', {
        prefs: next,
      })
      setLaunch(saved)
      return { ok: true, prefs: saved }
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '保存启动偏好失败')
      return { ok: false, prefs: launch }
    }
  }

  async function toggleAutoStart(next: boolean) {
    setBusy('autostart')
    try {
      const res = await saveLaunch({ autoStart: next, silentStart: launch.silentStart })
      if (!res.ok) return
      const regOk = await writeAutostart(res.prefs.autoStart, res.prefs.silentStart)
      if (!regOk) return
      showToast('ok', next ? '已开启开机自启' : '已关闭开机自启')
    } finally {
      setBusy(null)
    }
  }

  async function toggleSilentStart(next: boolean) {
    setBusy('silent')
    try {
      const res = await saveLaunch({ autoStart: launch.autoStart, silentStart: next })
      if (!res.ok) return
      if (res.prefs.autoStart) {
        const regOk = await writeAutostart(true, next)
        if (!regOk) return
      }
      showToast('ok', next ? '已开启静默启动' : '已关闭静默启动')
    } finally {
      setBusy(null)
    }
  }

  async function saveLocal(key: string, patch: Parameters<typeof api.patchLocal>[0], ok: string): Promise<boolean> {
    setSaveError(null)
    setBusy(key)
    try {
      const next = await api.patchLocal(patch)
      setSettings(next)
      setDraftPort(String(next.local.mixedPort))
      showToast('ok', ok)
      return true
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : '保存失败')
      try {
        const truth = await api.settings()
        setSettings(truth)
        setDraftPort(String(truth.local.mixedPort))
        useUIStore.getState().setThemePreference(toThemeChoice(truth.local.themeOverride || truth.general.theme))
      } catch {
        // Ignore secondary read failure.
      }
      return false
    } finally {
      setBusy(null)
    }
  }

  async function saveShared(patch: Parameters<typeof api.patchShared>[0], ok: string): Promise<boolean> {
    setSaveError(null)
    setBusy('shared')
    try {
      setSettings(await api.patchShared(patch))
      showToast('ok', ok)
      return true
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : '保存失败')
      return false
    } finally {
      setBusy(null)
    }
  }

  async function changeMethod(method: TakeoverMethod) {
    setSaveError(null)
    setBusy('method')
    const enabled = useSnapshotStore.getState().snapshot?.takeover.enabled ?? false
    try {
      await api.setTakeover(enabled, method)
      setSettings(await api.settings())
      showToast('ok', '已切换接管方式')
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : '切换接管方式失败')
    } finally {
      setBusy(null)
    }
  }

  async function flushCache() {
    setBusy('flushCache')
    try {
      await api.flushCache()
      showToast('ok', '已清理 DNS 与 FakeIP 缓存')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '清理缓存失败')
    } finally {
      setBusy(null)
    }
  }

  async function updateAssetsNow() {
    setBusy('updateAssets')
    try {
      const res = await api.updateRuleAssets()
      if (res.updated > 0) {
        showToast('ok', `规则库已更新 ${res.updated} 项${res.failed > 0 ? `，${res.failed} 项失败` : ''}`)
      } else if (res.failed > 0) {
        showToast('error', `规则库更新失败：${res.error || `${res.failed} 项未完成`}`)
      } else {
        showToast('ok', '内置规则库已是最新')
      }
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '更新规则库失败')
    } finally {
      setBusy(null)
    }
  }
}

function NumberSettingRow({
  label,
  suffix,
  value,
  min,
  max,
  onCommit,
}: {
  label: string
  suffix?: string
  value: number
  min: number
  max: number
  onCommit: (value: number) => Promise<boolean> | boolean
}) {
  const [draft, setDraft] = useState(String(value))

  useEffect(() => {
    setDraft(String(value))
  }, [value])

  const parsed = Number(draft)
  const invalid = draft.trim() === '' || !Number.isFinite(parsed) || parsed < min || parsed > max

  const commit = () => {
    if (!Number.isFinite(parsed) || draft.trim() === '') {
      setDraft(String(value))
      return
    }
    const clamped = Math.min(max, Math.max(min, Math.round(parsed)))
    setDraft(String(clamped))
    if (clamped !== value) {
      void Promise.resolve(onCommit(clamped)).then((ok) => {
        if (ok === false) setDraft(String(value))
      })
    }
  }

  return (
    <SettingRow
      label={label}
      hint={
        invalid ? (
          <span style={{ color: 'var(--danger)' }}>请输入 {min} – {max} 之间的整数</span>
        ) : (
          `允许范围 ${min} – ${max}（失焦或回车自动保存）`
        )
      }
    >
      <AffixedInput
        small
        suffix={suffix}
        error={invalid}
        containerStyle={{ width: suffix ? 114 : 96 }}
        inputClassName="tnum"
        value={draft}
        onChange={(event) => setDraft(event.target.value.replace(/[^0-9]/g, ''))}
        onBlur={commit}
        onKeyDown={(event) => {
          if (event.key === 'Enter') commit()
        }}
      />
    </SettingRow>
  )
}
