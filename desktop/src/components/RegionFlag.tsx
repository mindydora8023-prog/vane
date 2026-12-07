/**
 * Zero-dependency geometric SVG region/flag badges.
 *
 * Windows lacks color emoji flag fonts, so rendering raw flag emojis turns into
 * monochrome "HK / JP" letters. Crisp 20x14 inline SVGs render sharply at any DPI
 * (including 150% on 2560x1600) with zero bundle overhead.
 */

import { memo, useId } from 'react'

const REGION_KEYWORDS: [RegExp, string][] = [
  [/香港|hong\s*kong|\bhk\b|\bhkg\b/i, 'HK'],
  [/台湾|台灣|taiwan|taipei|\btw\b|\btpe\b/i, 'TW'],
  [/日本|东京|大阪|japan|tokyo|osaka|\bjp\b|\bnrt\b|\bkix\b/i, 'JP'],
  [/新加坡|狮城|singapore|\bsg\b|\bsin\b/i, 'SG'],
  [/美国|洛杉矶|圣何塞|硅谷|西雅图|纽约|芝加哥|达拉斯|united\s*states|america|\bus\b|\busa\b|\blax\b|\bsjc\b|\bsea\b|\bord\b|\bjfk\b/i, 'US'],
  [/英国|伦敦|united\s*kingdom|britain|london|\buk\b|\bgb\b|\blhr\b/i, 'GB'],
  [/德国|法兰克福|germany|frankfurt|\bde\b|\bfra\b/i, 'DE'],
  [/韩国|首尔|korea|seoul|\bkr\b|\bicn\b/i, 'KR'],
  [/加拿大|多伦多|温哥华|canada|toronto|vancouver|\bca\b|\byyz\b|\byvr\b/i, 'CA'],
  [/澳大利亚|澳洲|悉尼|墨尔本|australia|sydney|melbourne|\bau\b|\bsyd\b/i, 'AU'],
  [/法国|巴黎|france|paris|\bfr\b|\bcdg\b/i, 'FR'],
  [/荷兰|阿姆斯特丹|netherlands|amsterdam|\bnl\b|\bams\b/i, 'NL'],
  [/印度|孟买|india|mumbai|\bin\b|\bbom\b/i, 'IN'],
  [/土耳其|伊斯坦布尔|turkey|türkiye|istanbul|\btr\b|\bist\b/i, 'TR'],
  [/阿根廷|argentina|\bar\b|\beze\b/i, 'AR'],
  [/俄罗斯|莫斯科|russia|moscow|\bru\b|\bsvo\b/i, 'RU'],
  [/巴西|圣保罗|brazil|sao\s*paulo|\bbr\b|\bgru\b/i, 'BR'],
  [/马来西亚|吉隆坡|malaysia|kuala\s*lumpur|\bmy\b|\bkul\b/i, 'MY'],
  [/泰国|曼谷|thailand|bangkok|\bth\b|\bbkk\b/i, 'TH'],
  [/越南|胡志明|河内|vietnam|\bvn\b|\bsgn\b/i, 'VN'],
  [/菲律宾|马尼拉|philippines|manila|\bph\b|\bmnl\b/i, 'PH'],
  [/印尼|印度尼西亚|雅加达|indonesia|jakarta|\bid\b|\bcgk\b/i, 'ID'],
  [/瑞士|苏黎世|switzerland|zurich|\bch\b|\bzrh\b/i, 'CH'],
  [/瑞典|斯德哥尔摩|sweden|stockholm|\bse\b|\barn\b/i, 'SE'],
  [/芬兰|赫尔辛基|finland|helsinki|\bfi\b|\bhel\b/i, 'FI'],
  [/挪威|奥斯陆|norway|oslo|\bno\b|\bosl\b/i, 'NO'],
  [/意大利|米兰|罗马|italy|milan|rome|\bit\b|\bmxp\b/i, 'IT'],
  [/西班牙|马德里|spain|madrid|\bes\b|\bmad\b/i, 'ES'],
  [/波兰|华沙|poland|warsaw|\bpl\b|\bwaw\b/i, 'PL'],
  [/乌克兰|基辅|ukraine|kyiv|\bua\b/i, 'UA'],
  [/爱尔兰|都柏林|ireland|dublin|\bie\b|\bdub\b/i, 'IE'],
  [/阿联酋|迪拜|uae|dubai|\bae\b|\bdxb\b/i, 'AE'],
  [/中国|回国|大陆|china|beijing|shanghai|\bcn\b/i, 'CN'],
]

/** Extract a 2-letter ISO region code from regional indicator emoji pairs (e.g. 🇭🇰 -> HK). */
function extractEmojiFlagCode(name: string): string | null {
  const chars = Array.from(name)
  for (let i = 0; i < chars.length - 1; i += 1) {
    const c1 = chars[i]!.codePointAt(0) ?? 0
    const c2 = chars[i + 1]!.codePointAt(0) ?? 0
    if (c1 >= 0x1f1e6 && c1 <= 0x1f1ff && c2 >= 0x1f1e6 && c2 <= 0x1f1ff) {
      const code = String.fromCharCode(65 + (c1 - 0x1f1e6), 65 + (c2 - 0x1f1e6))
      return code === 'UK' ? 'GB' : code
    }
  }
  return null
}

export const COUNTRY_NAMES: Record<string, string> = {
  HK: '香港',
  TW: '台湾',
  JP: '日本',
  SG: '新加坡',
  US: '美国',
  GB: '英国',
  DE: '德国',
  KR: '韩国',
  CA: '加拿大',
  AU: '澳洲',
  FR: '法国',
  NL: '荷兰',
  IN: '印度',
  TR: '土耳其',
  AR: '阿根廷',
  RU: '俄罗斯',
  BR: '巴西',
  MY: '马来',
  TH: '泰国',
  VN: '越南',
  PH: '菲律宾',
  ID: '印尼',
  CH: '瑞士',
  SE: '瑞典',
  FI: '芬兰',
  NO: '挪威',
  IT: '意大利',
  ES: '西班牙',
  PL: '波兰',
  UA: '乌克兰',
  IE: '爱尔兰',
  AE: '阿联酋',
  CN: '中国',
}

export function countryName(code: string): string {
  if (!code) return '其他'
  return COUNTRY_NAMES[code.toUpperCase()] ?? code.toUpperCase()
}

/**
 * Strip redundant regional-indicator flag emojis (e.g. 🇭🇰) and internal provider
 * disambiguation suffixes (e.g. " · a7ca") for clean display, without mutating
 * the underlying node identifier.
 */
export function cleanNodeDisplayName(name: string): string {
  const cleaned = name
    .replace(/[\u{1F1E6}-\u{1F1FF}]{2}/gu, '')
    .replace(/\s+·\s+[0-9a-f]{4,8}$/i, '')
    .replace(/^[\s|·\-–—/]+/, '')
    .replace(/\s{2,}/g, ' ')
    .trim()
  return cleaned || name
}

/** Resolve an ISO-3166 alpha-2 code from measured exit country or node name heuristics. */
export function resolveCountryCode(node: { name: string; exitCountry?: string }): string {
  const measured = (node.exitCountry ?? '').trim().toUpperCase()
  if (/^[A-Z]{2}$/.test(measured)) {
    return measured === 'UK' ? 'GB' : measured
  }
  const fromEmoji = extractEmojiFlagCode(node.name)
  if (fromEmoji) return fromEmoji

  for (const [pattern, code] of REGION_KEYWORDS) {
    if (pattern.test(node.name)) return code
  }
  return ''
}

function FlagArt({ code }: { code: string }) {
  switch (code) {
    case 'HK':
      return (
        <>
          <rect width="20" height="14" fill="#DE2910" />
          <g transform="translate(10 7)" fill="#FFFFFF">
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.2" transform="rotate(15)" />
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.2" transform="rotate(87)" />
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.2" transform="rotate(159)" />
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.2" transform="rotate(231)" />
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.2" transform="rotate(303)" />
            <circle cx="0" cy="0" r="1.1" fill="#DE2910" />
          </g>
        </>
      )
    case 'TW':
      return (
        <>
          <rect width="20" height="14" fill="#FE0000" />
          <rect width="10" height="7" fill="#000095" />
          <circle cx="5" cy="3.5" r="1.9" fill="#FFFFFF" />
        </>
      )
    case 'JP':
      return (
        <>
          <rect width="20" height="14" fill="#F8FAFC" />
          <circle cx="10" cy="7" r="3.8" fill="#BC002D" />
        </>
      )
    case 'SG':
      return (
        <>
          <rect width="20" height="7" fill="#EF3340" />
          <rect y="7" width="20" height="7" fill="#FFFFFF" />
          <circle cx="4.6" cy="3.5" r="2.2" fill="#FFFFFF" />
          <circle cx="5.5" cy="3.5" r="1.8" fill="#EF3340" />
          <circle cx="7.4" cy="2.6" r="0.55" fill="#FFFFFF" />
          <circle cx="7.4" cy="4.4" r="0.55" fill="#FFFFFF" />
        </>
      )
    case 'US':
      return (
        <>
          <rect width="20" height="14" fill="#FFFFFF" />
          <rect y="0" width="20" height="2" fill="#B22234" />
          <rect y="4" width="20" height="2" fill="#B22234" />
          <rect y="8" width="20" height="2" fill="#B22234" />
          <rect y="12" width="20" height="2" fill="#B22234" />
          <rect width="9.5" height="7.8" fill="#3C3B6E" />
          <circle cx="2.5" cy="2.2" r="0.6" fill="#FFFFFF" />
          <circle cx="5" cy="2.2" r="0.6" fill="#FFFFFF" />
          <circle cx="7.5" cy="2.2" r="0.6" fill="#FFFFFF" />
          <circle cx="3.7" cy="4" r="0.6" fill="#FFFFFF" />
          <circle cx="6.2" cy="4" r="0.6" fill="#FFFFFF" />
          <circle cx="2.5" cy="5.8" r="0.6" fill="#FFFFFF" />
          <circle cx="5" cy="5.8" r="0.6" fill="#FFFFFF" />
          <circle cx="7.5" cy="5.8" r="0.6" fill="#FFFFFF" />
        </>
      )
    case 'GB':
      return (
        <>
          <rect width="20" height="14" fill="#012169" />
          <path d="M0 0L20 14M20 0L0 14" stroke="#FFFFFF" strokeWidth="2.4" />
          <path d="M0 0L20 14M20 0L0 14" stroke="#C8102E" strokeWidth="1.2" />
          <path d="M10 0V14M0 7H20" stroke="#FFFFFF" strokeWidth="4" />
          <path d="M10 0V14M0 7H20" stroke="#C8102E" strokeWidth="2.2" />
        </>
      )
    case 'DE':
      return (
        <>
          <rect width="20" height="4.67" fill="#18181B" />
          <rect y="4.67" width="20" height="4.67" fill="#DD0000" />
          <rect y="9.33" width="20" height="4.67" fill="#FFCE00" />
        </>
      )
    case 'KR':
      return (
        <>
          <rect width="20" height="14" fill="#FFFFFF" />
          <circle cx="10" cy="7" r="3.4" fill="#CD2E3A" />
          <path d="M6.6 7a3.4 3.4 0 0 0 6.8 0a1.7 1.7 0 0 1-3.4 0a1.7 1.7 0 0 0-3.4 0Z" fill="#0047A0" />
          <path d="M3.2 3.2L5 2M15 2l1.8 1.2M3.2 10.8L5 12M15 12l1.8-1.2" stroke="#18181B" strokeWidth="1.1" />
        </>
      )
    case 'CA':
      return (
        <>
          <rect width="20" height="14" fill="#FFFFFF" />
          <rect width="4.6" height="14" fill="#D80621" />
          <rect x="15.4" width="4.6" height="14" fill="#D80621" />
          <path d="M10 3.2L11.2 6h2l-1.5 1.5.5 2-2.2-1-2.2 1 .5-2L6.8 6h2Z" fill="#D80621" />
        </>
      )
    case 'AU':
      return (
        <>
          <rect width="20" height="14" fill="#00008B" />
          <rect width="9.5" height="7" fill="#012169" />
          <path d="M0 0L9.5 7M9.5 0L0 7" stroke="#FFFFFF" strokeWidth="1.2" />
          <path d="M4.75 0V7M0 3.5H9.5" stroke="#FFFFFF" strokeWidth="2.2" />
          <path d="M4.75 0V7M0 3.5H9.5" stroke="#C8102E" strokeWidth="1.2" />
          <circle cx="14.5" cy="4.2" r="0.9" fill="#FFFFFF" />
          <circle cx="16.5" cy="7" r="0.8" fill="#FFFFFF" />
          <circle cx="13.5" cy="9.8" r="0.9" fill="#FFFFFF" />
          <circle cx="4.8" cy="10.5" r="1.2" fill="#FFFFFF" />
        </>
      )
    case 'FR':
      return (
        <>
          <rect width="6.67" height="14" fill="#0055A4" />
          <rect x="6.67" width="6.67" height="14" fill="#FFFFFF" />
          <rect x="13.33" width="6.67" height="14" fill="#EF4135" />
        </>
      )
    case 'NL':
      return (
        <>
          <rect width="20" height="4.67" fill="#AE1C28" />
          <rect y="4.67" width="20" height="4.67" fill="#FFFFFF" />
          <rect y="9.33" width="20" height="4.67" fill="#21468B" />
        </>
      )
    case 'IN':
      return (
        <>
          <rect width="20" height="4.67" fill="#FF9933" />
          <rect y="4.67" width="20" height="4.67" fill="#FFFFFF" />
          <rect y="9.33" width="20" height="4.67" fill="#138808" />
          <circle cx="10" cy="7" r="1.6" fill="none" stroke="#000080" strokeWidth="0.9" />
        </>
      )
    case 'TR':
      return (
        <>
          <rect width="20" height="14" fill="#E30A17" />
          <circle cx="8" cy="7" r="3.4" fill="#FFFFFF" />
          <circle cx="9" cy="7" r="2.7" fill="#E30A17" />
          <circle cx="12.5" cy="7" r="1.1" fill="#FFFFFF" />
        </>
      )
    case 'AR':
      return (
        <>
          <rect width="20" height="4.67" fill="#74ACDF" />
          <rect y="4.67" width="20" height="4.67" fill="#FFFFFF" />
          <rect y="9.33" width="20" height="4.67" fill="#74ACDF" />
          <circle cx="10" cy="7" r="1.6" fill="#F6B40E" />
        </>
      )
    case 'RU':
      return (
        <>
          <rect width="20" height="4.67" fill="#FFFFFF" />
          <rect y="4.67" width="20" height="4.67" fill="#0039A6" />
          <rect y="9.33" width="20" height="4.67" fill="#D52B1E" />
        </>
      )
    case 'BR':
      return (
        <>
          <rect width="20" height="14" fill="#009C3B" />
          <polygon points="10,2 17.5,7 10,12 2.5,7" fill="#FFDF00" />
          <circle cx="10" cy="7" r="2.5" fill="#002776" />
        </>
      )
    case 'MY':
      return (
        <>
          <rect width="20" height="14" fill="#FFFFFF" />
          <rect y="0" width="20" height="2.4" fill="#CC0001" />
          <rect y="4.8" width="20" height="2.4" fill="#CC0001" />
          <rect y="9.6" width="20" height="2.4" fill="#CC0001" />
          <rect width="10" height="7.6" fill="#010066" />
          <circle cx="4.8" cy="3.8" r="2" fill="#FFCC00" />
          <circle cx="5.6" cy="3.8" r="1.6" fill="#010066" />
        </>
      )
    case 'TH':
      return (
        <>
          <rect width="20" height="14" fill="#A51931" />
          <rect y="2.4" width="20" height="9.2" fill="#F4F5F8" />
          <rect y="4.6" width="20" height="4.8" fill="#2D2A4A" />
        </>
      )
    case 'VN':
      return (
        <>
          <rect width="20" height="14" fill="#DA251D" />
          <polygon points="10,3 11.1,6.1 14.3,6.1 11.7,8 12.6,11.1 10,9.2 7.4,11.1 8.3,8 5.7,6.1 8.9,6.1" fill="#FFFF00" />
        </>
      )
    case 'CH':
      return (
        <>
          <rect width="20" height="14" fill="#D52B1E" />
          <rect x="8.6" y="3" width="2.8" height="8" fill="#FFFFFF" />
          <rect x="6" y="5.6" width="8" height="2.8" fill="#FFFFFF" />
        </>
      )
    case 'SE':
      return (
        <>
          <rect width="20" height="14" fill="#006AA7" />
          <rect x="5.5" width="2.8" height="14" fill="#FECC00" />
          <rect y="5.6" width="20" height="2.8" fill="#FECC00" />
        </>
      )
    case 'FI':
      return (
        <>
          <rect width="20" height="14" fill="#FFFFFF" />
          <rect x="5.5" width="3" height="14" fill="#003580" />
          <rect y="5.5" width="20" height="3" fill="#003580" />
        </>
      )
    case 'NO':
      return (
        <>
          <rect width="20" height="14" fill="#BA0C2F" />
          <rect x="5" width="3.6" height="14" fill="#FFFFFF" />
          <rect y="5.2" width="20" height="3.6" fill="#FFFFFF" />
          <rect x="5.9" width="1.8" height="14" fill="#00205B" />
          <rect y="6.1" width="20" height="1.8" fill="#00205B" />
        </>
      )
    case 'IT':
      return (
        <>
          <rect width="6.67" height="14" fill="#009246" />
          <rect x="6.67" width="6.67" height="14" fill="#FFFFFF" />
          <rect x="13.33" width="6.67" height="14" fill="#CE2B37" />
        </>
      )
    case 'ES':
      return (
        <>
          <rect width="20" height="3.5" fill="#AA151B" />
          <rect y="3.5" width="20" height="7" fill="#F1BF00" />
          <rect y="10.5" width="20" height="3.5" fill="#AA151B" />
        </>
      )
    case 'PL':
      return (
        <>
          <rect width="20" height="7" fill="#FFFFFF" />
          <rect y="7" width="20" height="7" fill="#DC143C" />
        </>
      )
    case 'UA':
      return (
        <>
          <rect width="20" height="7" fill="#0057B7" />
          <rect y="7" width="20" height="7" fill="#FFD700" />
        </>
      )
    case 'IE':
      return (
        <>
          <rect width="6.67" height="14" fill="#169B62" />
          <rect x="6.67" width="6.67" height="14" fill="#FFFFFF" />
          <rect x="13.33" width="6.67" height="14" fill="#FF883E" />
        </>
      )
    case 'AE':
      return (
        <>
          <rect x="5" width="15" height="4.67" fill="#00732F" />
          <rect x="5" y="4.67" width="15" height="4.67" fill="#FFFFFF" />
          <rect x="5" y="9.33" width="15" height="4.67" fill="#111111" />
          <rect width="5" height="14" fill="#FF0000" />
        </>
      )
    case 'CN':
      return (
        <>
          <rect width="20" height="14" fill="#DE2910" />
          <polygon points="4.4,2.4 5,4.2 6.8,4.2 5.3,5.2 5.9,7 4.4,5.9 2.9,7 3.5,5.2 2,4.2 3.8,4.2" fill="#FFDE00" />
        </>
      )
    case 'PH':
      return (
        <>
          <rect width="20" height="7" fill="#0038A8" />
          <rect y="7" width="20" height="7" fill="#CE1126" />
          <polygon points="0,0 8.5,7 0,14" fill="#FFFFFF" />
          <circle cx="3.2" cy="7" r="1.4" fill="#FCD116" />
        </>
      )
    case 'ID':
      return (
        <>
          <rect width="20" height="7" fill="#FF0000" />
          <rect y="7" width="20" height="7" fill="#FFFFFF" />
        </>
      )
    default:
      if (/^[A-Z]{2}$/.test(code)) {
        return (
          <>
            <rect width="20" height="14" fill="var(--surface-raised)" />
            <text
              x="10"
              y="9.7"
              textAnchor="middle"
              fill="var(--text-muted)"
              fontSize="7.5"
              fontWeight="700"
              fontFamily="ui-monospace, monospace"
            >
              {code}
            </text>
          </>
        )
      }
      return (
        <>
          <rect width="20" height="14" fill="var(--surface-raised)" />
          <circle cx="10" cy="7" r="4.2" fill="none" stroke="var(--text-faint)" strokeWidth="1.1" />
          <ellipse cx="10" cy="7" rx="2" ry="4.2" fill="none" stroke="var(--text-faint)" strokeWidth="0.9" />
          <line x1="5.8" y1="7" x2="14.2" y2="7" stroke="var(--text-faint)" strokeWidth="0.9" />
        </>
      )
  }
}

/** Crisp 20x14 rounded SVG flag badge. */
export const RegionFlag = memo(function RegionFlag({
  code,
  size = 20,
}: {
  code: string
  size?: number
}) {
  const clipId = useId()
  const height = Math.round((size * 14) / 20)
  return (
    <svg
      width={size}
      height={height}
      viewBox="0 0 20 14"
      aria-hidden="true"
      style={{
        flex: 'none',
        borderRadius: 3,
        display: 'block',
        boxShadow: '0 0 0 1px var(--border-strong)',
      }}
    >
      <defs>
        <clipPath id={clipId}>
          <rect width="20" height="14" rx="2.5" />
        </clipPath>
      </defs>
      <g clipPath={`url(#${clipId})`}>
        <FlagArt code={code} />
      </g>
    </svg>
  )
})
