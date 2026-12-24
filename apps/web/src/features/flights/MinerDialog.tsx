import { FormEvent, useEffect, useState } from 'react';
import type { components } from '../../api/schema.d.ts';

export type AdapterInfo = components['schemas']['AdapterInfo'];

export const CUSTOM_VERSION = '__custom_url__';

const DEFAULT_ALGORITHM: Record<string, string> = {
  xmrig: 'rx/0',
  srbminer: 'randomx',
  'cpuminer-opt': 'yespower',
  lolminer: 'kawpow',
  rigel: 'kawpow',
  gminer: 'kawpow',
  teamredminer: 'kawpow',
  bzminer: 'kheavyhash',
};

const ALGO_PRESETS = [
  'rx/0',
  'randomx',
  'rx/wow',
  'cn/gpu',
  'ghostrider',
  'yespower',
  'argon2d',
  'kawpow',
  'etchash',
  'autolykos2',
  'kheavyhash',
  'nexapow',
  'blake3',
  'dynexsolve',
  'sha256',
  'scrypt',
];

/** Infers a miner display name from a package download URL (HiveOS Custom behavior). */
export function inferMinerName(url: string): string {
  try {
    const pathname = new URL(url).pathname;
    const filename = decodeURIComponent(pathname.split('/').pop() ?? '');
    return filename
      .replace(/\.(tar\.(gz|xz|bz2|zst)|tgz|txz|zip)$/i, '')
      .replace(/[-_]v?\d+(?:\.\d+)*(?:[-_.].*)?$/i, '');
  } catch {
    return '';
  }
}

export interface MinerDialogState {
  miner: {
    adapter: string;
    name: string;
    version: string;
    url: string;
    executable: string;
    sha256: string;
  };
  config: {
    algorithm: string;
    wallet_template: string;
    password: string;
    pool_urls: string[];
    api_port: string;
    threads: string;
    cpus: string;
    extra_args: string;
    user_config: string;
  };
}

export function defaultMiner(adapter?: AdapterInfo): MinerDialogState['miner'] {
  if (!adapter) {
    return { adapter: 'hive-custom', name: '', version: '', url: '', executable: '', sha256: '' };
  }
  const latest = adapter.releases?.[0];
  if (latest) {
    return {
      adapter: adapter.id,
      name: adapter.name,
      version: latest.version,
      url: latest.url,
      executable: latest.executable,
      sha256: latest.sha256 ?? '',
    };
  }
  return {
    adapter: adapter.id,
    name: adapter.name,
    version: '',
    url: '',
    executable: '',
    sha256: '',
  };
}

export function defaultConfig(adapterId: string): MinerDialogState['config'] {
  return {
    algorithm: DEFAULT_ALGORITHM[adapterId] ?? '',
    wallet_template: '%WAL%.%WORKER_NAME%',
    password: 'x',
    pool_urls: [],
    api_port: '',
    threads: '',
    cpus: '',
    extra_args: '',
    user_config: '',
  };
}

interface MinerDialogProps {
  adapter?: AdapterInfo;
  initial: MinerDialogState;
  onApply: (next: MinerDialogState) => void;
  onClose: () => void;
}

export function MinerDialog({ adapter, initial, onApply, onClose }: MinerDialogProps) {
  const isCustom = !adapter || adapter.id === 'hive-custom';
  const releases = adapter?.releases ?? [];

  const [versionPick, setVersionPick] = useState(() => {
    if (isCustom || releases.length === 0) return CUSTOM_VERSION;
    const hit = releases.find((r) => r.version === initial.miner.version && r.url === initial.miner.url);
    return hit ? hit.version : CUSTOM_VERSION;
  });
  const [name, setName] = useState(initial.miner.name || adapter?.name || '');
  const [prevUrl, setPrevUrl] = useState(initial.miner.url);
  const [url, setUrl] = useState(initial.miner.url);
  const [executable, setExecutable] = useState(initial.miner.executable);
  const [customVersion, setCustomVersion] = useState(initial.miner.version);
  const [sha256, setSha256] = useState(initial.miner.sha256);

  const [algorithm, setAlgorithm] = useState(initial.config.algorithm);
  const [walletTemplate, setWalletTemplate] = useState(initial.config.wallet_template || '%WAL%.%WORKER_NAME%');
  const [poolUrlsText, setPoolUrlsText] = useState(initial.config.pool_urls.join('\n'));
  const [password, setPassword] = useState(initial.config.password || 'x');
  const [apiPort, setApiPort] = useState(initial.config.api_port);
  const [threads, setThreads] = useState(initial.config.threads);
  const [cpus, setCpus] = useState(initial.config.cpus);
  const [extraArgs, setExtraArgs] = useState(initial.config.extra_args);
  const [userConfig, setUserConfig] = useState(initial.config.user_config);
  const [errMsg, setErrMsg] = useState('');

  const manualUrl = isCustom || releases.length === 0 || versionPick === CUSTOM_VERSION;

  useEffect(() => {
    if (isCustom || versionPick === CUSTOM_VERSION) return;
    const rel = releases.find((r) => r.version === versionPick);
    if (rel) {
      setUrl(rel.url);
      setExecutable(rel.executable);
      setCustomVersion(rel.version);
      setSha256(rel.sha256 ?? '');
    }
  }, [versionPick, isCustom, releases]);

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    const poolUrls = poolUrlsText
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);

    if (manualUrl && url.trim() && !/^https?:\/\/\S+$/.test(url.trim())) {
      setErrMsg('安装链接必须以 http:// 或 https:// 开头');
      return;
    }
    if (sha256.trim() && !/^[a-fA-F0-9]{64}$/.test(sha256.trim())) {
      setErrMsg('SHA256 必须为 64 位十六进制字符串');
      return;
    }
    if (isCustom && !name.trim()) {
      setErrMsg('请输入自定义挖矿软件名称');
      return;
    }

    const chosenRel = !manualUrl ? releases.find((r) => r.version === versionPick) : undefined;
    const nextMiner: MinerDialogState['miner'] = chosenRel
      ? {
          adapter: adapter!.id,
          name: adapter!.name,
          version: chosenRel.version,
          url: chosenRel.url,
          executable: chosenRel.executable,
          sha256: chosenRel.sha256 ?? '',
        }
      : {
          adapter: isCustom ? 'hive-custom' : adapter!.id,
          name: isCustom ? name.trim() : adapter!.name,
          version: customVersion.trim() || (isCustom ? '' : 'custom'),
          url: url.trim(),
          executable: executable.trim(),
          sha256: sha256.trim(),
        };

    onApply({
      miner: nextMiner,
      config: {
        algorithm: algorithm.trim(),
        wallet_template: walletTemplate.trim() || '%WAL%.%WORKER_NAME%',
        password: password,
        pool_urls: poolUrls,
        api_port: apiPort.trim(),
        threads: threads.trim(),
        cpus: cpus.trim(),
        extra_args: extraArgs.trim(),
        user_config: userConfig,
      },
    });
  };

  return (
    <div className="modal-overlay" onClick={onClose}>
      <form className="modal-dialog wide" onClick={(e) => e.stopPropagation()} onSubmit={handleSubmit}>
        <div className="modal-header">
          <h2>{isCustom ? 'Custom 自定义矿工配置' : `${adapter?.name} 配置`}</h2>
          <button type="button" className="btn" onClick={onClose}>关闭</button>
        </div>

        {isCustom && (
          <div className="alert-banner warn">
            完整兼容标准 HiveOS 自定义矿工包（h-manifest.conf / h-config.sh / h-run.sh / h-stats.sh，支持 .tar.gz / .tar.bz2 / .tar.xz）。Agent 会自动建立虚拟 /hive、/hive-config、/var/log/miner 与 gpu-stats.json 运行环境。
          </div>
        )}
        {errMsg && <div className="alert-banner error">{errMsg}</div>}

        <div className="form-grid">
          {isCustom ? (
            <div className="form-field">
              <label className="form-label">挖矿软件名称（可根据链接自动识别） *</label>
              <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
            </div>
          ) : (
            releases.length > 0 && (
              <div className="form-field">
                <label className="form-label">官方版本</label>
                <select className="input mono" value={versionPick} onChange={(e) => setVersionPick(e.target.value)}>
                  {releases.map((r, i) => (
                    <option key={r.version} value={r.version}>
                      {i === 0 ? `${r.version}（最新）` : r.version}
                    </option>
                  ))}
                  <option value={CUSTOM_VERSION}>其他版本 / 镜像地址…</option>
                </select>
              </div>
            )
          )}

          <div className="form-field">
            <label className="form-label">加密算法</label>
            <input
              className="input mono"
              list="oasis-algo-presets"
              placeholder="例如 rx/0、randomx"
              value={algorithm}
              onChange={(e) => setAlgorithm(e.target.value)}
            />
            <datalist id="oasis-algo-presets">
              {ALGO_PRESETS.map((a) => <option key={a} value={a} />)}
            </datalist>
          </div>

          {manualUrl && (
            <>
              <div className="form-field full">
                <label className="form-label">安装链接 (http/https)</label>
                <input
                  className="input mono"
                  placeholder="https://.../miner-linux-x64.tar.gz"
                  value={url}
                  onChange={(e) => {
                    const next = e.target.value;
                    setUrl(next);
                    if (isCustom && (!name || name === inferMinerName(prevUrl))) {
                      setName(inferMinerName(next));
                    }
                    setPrevUrl(next);
                  }}
                />
              </div>
              {!isCustom && (
                <div className="form-field">
                  <label className="form-label">包内执行文件相对路径</label>
                  <input className="input mono" placeholder="xmrig" value={executable} onChange={(e) => setExecutable(e.target.value)} />
                </div>
              )}
              <div className="form-field">
                <label className="form-label">版本备注（可选）</label>
                <input className="input mono" value={customVersion} onChange={(e) => setCustomVersion(e.target.value)} />
              </div>
              <div className="form-field full">
                <label className="form-label">SHA256 校验（64 位十六进制，可选）</label>
                <input className="input mono" value={sha256} onChange={(e) => setSha256(e.target.value)} />
              </div>
            </>
          )}

          <div className="form-field">
            <label className="form-label">钱包与矿机模板</label>
            <input className="input mono" value={walletTemplate} onChange={(e) => setWalletTemplate(e.target.value)} placeholder="%WAL%.%WORKER_NAME%" />
          </div>
          <div className="form-field">
            <label className="form-label">矿池密码</label>
            <input className="input mono" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>

          <div className="form-field full">
            <label className="form-label">矿池地址（每行一个，按顺序自动 Failover）</label>
            <textarea className="textarea" style={{ minHeight: 72 }} value={poolUrlsText} onChange={(e) => setPoolUrlsText(e.target.value)} placeholder="stratum+ssl://pool1.example:443&#10;stratum+tcp://pool2.example:3333" />
          </div>

          <div className="form-field">
            <label className="form-label">本地 API 端口（可选）</label>
            <input className="input mono" type="number" min={1024} max={65535} value={apiPort} onChange={(e) => setApiPort(e.target.value)} placeholder="18080" />
          </div>

          {!isCustom ? (
            <>
              <div className="form-field">
                <label className="form-label">线程数 / CPU 绑核</label>
                <div style={{ display: 'flex', gap: 6 }}>
                  <input className="input mono" type="number" min={1} placeholder="线程数" value={threads} onChange={(e) => setThreads(e.target.value)} />
                  <input className="input mono" placeholder="0,1,2,3" value={cpus} onChange={(e) => setCpus(e.target.value)} />
                </div>
              </div>
              <div className="form-field full">
                <label className="form-label">额外参数 (extra_args，空格分隔)</label>
                <input className="input mono" value={extraArgs} onChange={(e) => setExtraArgs(e.target.value)} placeholder="--huge-pages --donate-level 1" />
              </div>
            </>
          ) : (
            <div className="form-field full">
              <label className="form-label">其他配置参数 (Extra config arguments / CUSTOM_USER_CONFIG)</label>
              <textarea
                className="textarea mono"
                style={{ minHeight: 88 }}
                value={userConfig}
                onChange={(e) => setUserConfig(e.target.value)}
                placeholder={'支持自由多行 CLI 参数、JSON 行及 HiveOS 占位符，例如：\n--disable-cpu --gpu-boost 3\n--wallet %WAL%.%WORKER_NAME% --pool %URL_HOST%:%URL_PORT%'}
              />
            </div>
          )}
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" onClick={onClose}>取消</button>
          <button type="submit" className="btn btn-primary">应用更改</button>
        </div>
      </form>
    </div>
  );
}
