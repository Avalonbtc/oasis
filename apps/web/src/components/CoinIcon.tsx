import { useEffect, useState, type CSSProperties } from 'react';

interface CoinIconProps {
  symbol?: string | null;
  size?: number;
  className?: string;
  style?: CSSProperties;
}

/**
 * Self-hosted authentic official token logos in /public/coins/.
 * Zero external CDN dependencies so icons load instantly everywhere (including offline / mainland China).
 */
const LOCAL_COIN_ICONS: Record<string, string> = {
  ADA: '/coins/ada.svg',
  ALEO: '/coins/aleo.png',
  ALPH: '/coins/alph.png',
  AVAX: '/coins/avax.svg',
  BCH: '/coins/bch.svg',
  BNB: '/coins/bnb.svg',
  BNT: '/coins/bnt.png',
  BTC: '/coins/btc.svg',
  CFX: '/coins/cfx.png',
  DASH: '/coins/dash.svg',
  DNX: '/coins/dnx.png',
  DOGE: '/coins/doge.svg',
  DOT: '/coins/dot.svg',
  ERG: '/coins/erg.png',
  ETC: '/coins/etc.svg',
  ETH: '/coins/eth.svg',
  ETHW: '/coins/eth.svg',
  FLUX: '/coins/flux.png',
  KAS: '/coins/kas.png',
  LTC: '/coins/ltc.svg',
  MATIC: '/coins/matic.svg',
  QUBIC: '/coins/qubic.png',
  RVN: '/coins/rvn.svg',
  SAL: '/coins/sal.png',
  SOL: '/coins/sol.svg',
  TRX: '/coins/trx.svg',
  USDC: '/coins/usdc.svg',
  USDT: '/coins/usdt.svg',
  XEL: '/coins/xel.png',
  XMR: '/coins/xmr.svg',
  XRP: '/coins/xrp.svg',
  ZEC: '/coins/zec.svg',
  ZEPH: '/coins/zeph.png',
};

const KNOWN_COLORS: Record<string, string> = {
  XMR: '#FF6600',
  QUBIC: '#1CECFB',
  BNT: '#ADFF00',
  BTC: '#F7931A',
  ETH: '#627EEA',
  ETHW: '#627EEA',
  ETC: '#3AB83A',
  KAS: '#70C7BA',
  ZEPH: '#2563EB',
  RVN: '#384182',
  ERG: '#FF5E18',
  FLUX: '#2B61D1',
  ALPH: '#FF5B5B',
  DNX: '#0EA5E9',
  ALEO: '#111827',
  ZEC: '#F4B728',
  LTC: '#345D9D',
  DOGE: '#C2A633',
  USDT: '#26A17B',
  USDC: '#2775CA',
};

const FALLBACK_PALETTE = [
  '#2563EB',
  '#0891B2',
  '#059669',
  '#D97706',
  '#DC2626',
  '#7C3AED',
  '#DB2777',
  '#4F46E5',
];

function normalizeSymbol(symbol?: string | null): string {
  return (symbol ?? '').trim().toUpperCase().replace(/[^A-Z0-9]/g, '');
}

/**
 * Returns the self-hosted official logo URL for a known coin symbol, or null if none is bundled.
 */
export function coinIconUrl(symbol?: string | null): string | null {
  const sym = normalizeSymbol(symbol);
  if (!sym) return null;
  return LOCAL_COIN_ICONS[sym] ?? null;
}

/**
 * Returns the deterministic brand color for a known coin symbol,
 * or a stable palette color hashed from any custom coin symbol.
 */
export function coinBrandColor(symbol?: string | null): string {
  const sym = normalizeSymbol(symbol);
  if (!sym) return '#475569';
  if (KNOWN_COLORS[sym]) return KNOWN_COLORS[sym];
  let hash = 0;
  for (let i = 0; i < sym.length; i++) {
    hash = (hash * 31 + sym.charCodeAt(i)) >>> 0;
  }
  return FALLBACK_PALETTE[hash % FALLBACK_PALETTE.length];
}

/**
 * Renders authentic official self-hosted token logos from /coins/,
 * falling back to a clean color-hashed monogram SVG only for custom unlisted symbols.
 */
export function CoinIcon({ symbol, size = 16, className, style }: CoinIconProps) {
  const sym = normalizeSymbol(symbol);
  const url = coinIconUrl(sym);
  const [imgError, setImgError] = useState(false);

  useEffect(() => {
    setImgError(false);
  }, [url]);

  if (url && !imgError) {
    return (
      <img
        src={url}
        alt={sym}
        width={size}
        height={size}
        loading="eager"
        decoding="async"
        onError={() => setImgError(true)}
        className={className}
        style={{
          width: size,
          height: size,
          borderRadius: '50%',
          objectFit: 'cover',
          display: 'inline-block',
          verticalAlign: 'middle',
          flexShrink: 0,
          ...style,
        }}
      />
    );
  }

  const bg = coinBrandColor(sym);
  const label = sym ? sym.slice(0, 2) : '?';
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      aria-hidden="true"
      className={className}
      style={{ display: 'inline-block', verticalAlign: 'middle', flexShrink: 0, ...style }}
    >
      <circle cx="12" cy="12" r="11" fill={bg} />
      <text
        x="12"
        y="12.5"
        textAnchor="middle"
        dominantBaseline="central"
        fill="#FFFFFF"
        fontSize={label.length > 1 ? '9.5' : '12'}
        fontWeight="700"
        fontFamily="ui-sans-serif, system-ui, sans-serif"
      >
        {label}
      </text>
    </svg>
  );
}
