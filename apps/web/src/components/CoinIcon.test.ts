import { describe, expect, it } from 'vitest';
import { coinBrandColor, coinIconUrl } from './CoinIcon';

describe('CoinIcon helpers', () => {
  it('resolves self-hosted authentic logo URLs for fleet coins', () => {
    expect(coinIconUrl('XMR')).toBe('/coins/xmr.svg');
    expect(coinIconUrl('qubic')).toBe('/coins/qubic.png');
    expect(coinIconUrl('BNT')).toBe('/coins/bnt.png');
    expect(coinIconUrl('ETHW')).toBe('/coins/eth.svg');
    expect(coinIconUrl('CUSTOMCOIN')).toBeNull();
    expect(coinIconUrl('')).toBeNull();
  });

  it('returns canonical or deterministic fallback colors', () => {
    expect(coinBrandColor('xmr')).toBe('#FF6600');
    expect(coinBrandColor('')).toBe('#475569');
    expect(coinBrandColor('MYCOIN')).toBe(coinBrandColor('mycoin'));
    expect(coinBrandColor('MYCOIN')).toMatch(/^#[0-9A-F]{6}$/i);
  });
});
