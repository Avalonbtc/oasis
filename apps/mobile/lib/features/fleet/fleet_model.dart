import '../../api/generated/oasis_api.dart';

enum TempLevel { ok, warn, crit, unknown }

TempLevel classifyTemp(double? tempC, {double limit = 85}) {
  if (tempC == null || !tempC.isFinite) return TempLevel.unknown;
  if (tempC >= limit) return TempLevel.crit;
  if (tempC >= limit - 10) return TempLevel.warn;
  return TempLevel.ok;
}

class GpuDriverInfo {
  final String prefix;
  final bool isAmd;
  final String version;

  const GpuDriverInfo({
    required this.prefix,
    required this.isAmd,
    required this.version,
  });
}

class CoinRate {
  final String coin;
  final String algorithm;
  final double hs;

  const CoinRate({
    required this.coin,
    required this.algorithm,
    required this.hs,
  });
}

class DerivedGpu {
  final String id;
  final int? bus;
  final String busId;
  final String vendor;
  final String subVendor;
  final String model;
  final String vbios;
  final String memType;
  final String memVendor;
  final double? tempC;
  final double? memTempC;
  final double? fanPct;
  final double? powerW;
  final double? powerLimitW;
  final double? powerMinW;
  final double? powerDefaultW;
  final double? powerMaxW;
  final double? utilPct;
  final int? coreMHz;
  final int? memMHz;
  final int? vramMB;
  final double? hashrateHS;
  final TempLevel level;

  const DerivedGpu({
    required this.id,
    this.bus,
    required this.busId,
    required this.vendor,
    required this.subVendor,
    required this.model,
    required this.vbios,
    required this.memType,
    required this.memVendor,
    this.tempC,
    this.memTempC,
    this.fanPct,
    this.powerW,
    this.powerLimitW,
    this.powerMinW,
    this.powerDefaultW,
    this.powerMaxW,
    this.utilPct,
    this.coreMHz,
    this.memMHz,
    this.vramMB,
    this.hashrateHS,
    required this.level,
  });

  String get subLabel {
    final memDesc = [memVendor, memType].where((s) => s.isNotEmpty).join(' ');
    final plRange = (powerMinW != null && powerDefaultW != null && powerMaxW != null)
        ? 'PL ${powerMinW!.round()} W, ${powerDefaultW!.round()} W, ${powerMaxW!.round()} W'
        : (powerLimitW != null ? 'PL ${powerLimitW!.round()} W' : '');
    final parts = [
      memDesc,
      vbios,
      plRange,
      if (memTempC != null) '显存 ${memTempC!.round()}°C',
    ].where((s) => s.isNotEmpty).toList();
    return parts.isEmpty ? (vendor.isNotEmpty ? vendor.toUpperCase() : 'GPU') : parts.join(' · ');
  }

  String get vendorBadge => subVendor.isNotEmpty ? subVendor : vendor.toUpperCase();
}

class DerivedMachine {
  final MachineSummary raw;
  final String id;
  final String farmId;
  final String name;
  final String host;
  final String groupName;
  final bool isController;
  final bool hasBmc;
  final bool bmcOnline;
  final String? powerState;
  final bool online;
  final int? offlineDurationSec;
  final double? minerUptimeSec;
  final String agentVersion;
  final double? totalHashrateHS;
  final double? cpuPct;
  final double? cpuTempC;
  final double? cpuPowerW;
  final int? logicalCpus;
  final String cpuModel;
  final bool cpuAes;
  final double? load1;
  final String loadSummary;
  final double? maxTempC;
  final TempLevel tempLevel;
  final double? powerW;
  final int sensorCount;
  final int runningInstances;
  final List<CoinRate> coinRates;
  final String minersSummary;
  final List<String> issues;
  final bool hasIssue;
  final List<GpuDriverInfo> gpuDrivers;
  final List<DerivedGpu> gpus;
  final List<String> localIps;
  final List<String> macAddrs;
  final String board;
  final String bios;
  final String osName;
  final String kernel;
  final String diskSummary;
  final String memSummary;
  final double gpuTempLimit;

  const DerivedMachine({
    required this.raw,
    required this.id,
    required this.farmId,
    required this.name,
    required this.host,
    required this.groupName,
    required this.isController,
    required this.hasBmc,
    required this.bmcOnline,
    this.powerState,
    required this.online,
    this.offlineDurationSec,
    this.minerUptimeSec,
    required this.agentVersion,
    this.totalHashrateHS,
    this.cpuPct,
    this.cpuTempC,
    this.cpuPowerW,
    this.logicalCpus,
    required this.cpuModel,
    required this.cpuAes,
    this.load1,
    required this.loadSummary,
    this.maxTempC,
    required this.tempLevel,
    this.powerW,
    required this.sensorCount,
    required this.runningInstances,
    required this.coinRates,
    required this.minersSummary,
    required this.issues,
    required this.hasIssue,
    required this.gpuDrivers,
    required this.gpus,
    required this.localIps,
    required this.macAddrs,
    required this.board,
    required this.bios,
    required this.osName,
    required this.kernel,
    required this.diskSummary,
    required this.memSummary,
    required this.gpuTempLimit,
  });

  String get vendorShort {
    if (gpus.isEmpty) return logicalCpus != null ? 'C ${logicalCpus}T' : 'C';
    final hasNv = gpus.any((g) => g.vendor.toLowerCase().contains('nvidia'));
    final hasAmd = gpus.any((g) => g.vendor.toLowerCase().contains('amd'));
    if (hasNv && hasAmd) return 'N+A';
    if (hasNv) return 'N';
    if (hasAmd) return 'A';
    return 'G×${gpus.length}';
  }
}

class FarmRateCard {
  final String coin;
  final String algorithm;
  final double hs;
  final int rigs;

  const FarmRateCard({
    required this.coin,
    required this.algorithm,
    required this.hs,
    required this.rigs,
  });
}

class FarmSummary {
  final int totalRigs;
  final int onlineRigs;
  final int offlineRigs;
  final int issueRigs;
  final int totalThreads;
  final int totalGpus;
  final int gpuRigs;
  final int hotGpus;
  final double? minCpuTempC;
  final double? maxCpuTempC;
  final double? avgCpuTempC;
  final double? minGpuTempC;
  final double? maxGpuTempC;
  final double? avgGpuTempC;
  final double? minTempC;
  final double? maxTempC;
  final double? avgTempC;
  final double totalPowerW;
  final bool hasPower;
  final double? dailyCostCny;
  final int bmcOnlineCount;
  final int runningInstances;
  final List<FarmRateCard> rateCards;

  const FarmSummary({
    required this.totalRigs,
    required this.onlineRigs,
    required this.offlineRigs,
    required this.issueRigs,
    required this.totalThreads,
    required this.totalGpus,
    this.gpuRigs = 0,
    required this.hotGpus,
    this.minCpuTempC,
    this.maxCpuTempC,
    this.avgCpuTempC,
    this.minGpuTempC,
    this.maxGpuTempC,
    this.avgGpuTempC,
    this.minTempC,
    this.maxTempC,
    this.avgTempC,
    required this.totalPowerW,
    required this.hasPower,
    this.dailyCostCny,
    required this.bmcOnlineCount,
    required this.runningInstances,
    required this.rateCards,
  });
}

double? _asDouble(dynamic v) => (v is num && v.isFinite) ? v.toDouble() : null;
int? _asInt(dynamic v) => (v is num && v.isFinite) ? v.toInt() : null;

String inferCoinFromAlgorithm(String algo) {
  final a = algo.trim().toLowerCase();
  if (a == 'rx/0' || a.startsWith('randomx')) return 'XMR';
  if (a.contains('pyrinhash')) return 'PRL';
  if (a.contains('kawpow')) return 'RVN';
  if (a.contains('kheavyhash')) return 'KAS';
  if (a.contains('autolykos2')) return 'ERG';
  if (a.contains('etchash')) return 'ETC';
  if (a.contains('ethash')) return 'ETH';
  if (a.contains('octopus')) return 'CFX';
  if (a.contains('nexapow')) return 'NEXA';
  if (a.contains('karlsenhash')) return 'KLS';
  if (a.contains('sha512256d')) return 'RXD';
  return '';
}

DerivedMachine deriveMachine(MachineSummary m, DateTime nowUtc) {
  final policyLimit = _asDouble(m.policy?['gpu_temp_limit_c']) ?? 85.0;
  final offlineSec = (!m.online && m.offlineSince != null)
      ? nowUtc.difference(m.offlineSince!.toUtc()).inSeconds.clamp(0, 1 << 30)
      : null;

  final issues = <String>[];
  if (!m.online) {
    issues.add(m.offlineReason == 'never_connected'
        ? '从未连接 Agent'
        : '离线 (${m.offlineReason})');
  }
  if (m.lastError != null && m.lastError!.isNotEmpty) {
    issues.add(m.lastError!);
  }

  double totalHS = 0;
  var hasHS = false;
  var runningInstances = 0;
  double? minUptime;
  final coinRates = <CoinRate>[];
  final minerNames = <String>[];
  final gpuRateByBus = <int, double>{};
  final gpuRateByIdx = <int, double>{};

  for (final rawInst in m.mining ?? const []) {
    if (rawInst is! Map<String, dynamic>) continue;
    final instName = (rawInst['instance'] as String?) ?? 'default';
    final label = (rawInst['miner_name'] as String?) ?? instName;
    if (label.isNotEmpty && !minerNames.contains(label)) minerNames.add(label);

    final phase = (rawInst['phase'] as String?) ?? '';
    final desired = (rawInst['desired'] as String?) ?? '';
    final alive = rawInst['process_alive'] == true || phase == 'running';

    if (phase == 'faulted' || phase == 'failed') {
      issues.add('$instName: 矿工故障');
    } else if (desired == 'running' && rawInst['process_alive'] == false) {
      issues.add('$instName: 进程未运行');
    }
    final err = rawInst['error'] as String?;
    if (err != null && err.isNotEmpty) {
      issues.add('$instName: $err');
    }

    final stats = rawInst['stats'] as Map<String, dynamic>?;
    if (stats?['connected'] == false) {
      issues.add('$instName: 矿池未连接');
    }

    if (alive) {
      runningInstances++;
      final up = _asDouble(stats?['uptime_sec']);
      if (up != null && up >= 0 && (minUptime == null || up < minUptime)) {
        minUptime = up;
      }
    }

    final hs = _asDouble(stats?['hashrate_hs']);
    if (hs != null) {
      totalHS += hs;
      hasHS = true;
      final algo = (stats?['algorithm'] as String?) ??
          (rawInst['configured_algo'] as String?) ??
          '';
      var coin = ((stats?['coin'] as String?) ??
              (rawInst['configured_coin'] as String?) ??
              '')
          .trim()
          .toUpperCase();
      if (coin.isEmpty && algo.isNotEmpty) {
        coin = inferCoinFromAlgorithm(algo);
      }
      coinRates.add(CoinRate(coin: coin.isEmpty ? '?' : coin, algorithm: algo, hs: hs));
    }

    final gpuHsList = stats?['gpu_hs'];
    if (gpuHsList is List) {
      for (int i = 0; i < gpuHsList.length; i++) {
        final item = gpuHsList[i];
        if (item is! Map<String, dynamic>) continue;
        final rate = _asDouble(item['hs']);
        if (rate == null) continue;
        final bus = _asInt(item['bus']);
        if (bus != null) {
          gpuRateByBus[bus] = (gpuRateByBus[bus] ?? 0) + rate;
        } else {
          gpuRateByIdx[i] = (gpuRateByIdx[i] ?? 0) + rate;
        }
      }
    }
  }

  final hw = m.hardware;
  final sys = m.system;
  final cpuTempC = _asDouble(sys?['cpu_temp_c']);
  final cpuPowerW = _asDouble(sys?['cpu_power_w']);
  double? maxTemp = cpuTempC;

  final hwGpus = (hw?['gpus'] as List<dynamic>? ?? const [])
      .whereType<Map<String, dynamic>>()
      .toList();
  final hwById = <String, Map<String, dynamic>>{};
  final hwByBusId = <String, Map<String, dynamic>>{};
  final hwByBus = <int, Map<String, dynamic>>{};
  for (final hg in hwGpus) {
    final id = (hg['id'] as String?) ?? '';
    final busId = (hg['bus_id'] as String?) ?? '';
    final bus = _asInt(hg['bus']);
    if (id.isNotEmpty) hwById[id] = hg;
    if (busId.isNotEmpty) hwByBusId[busId.toLowerCase()] = hg;
    if (bus != null) hwByBus[bus] = hg;
  }

  final sysGpus = (sys?['gpus'] as List<dynamic>? ?? const [])
      .whereType<Map<String, dynamic>>()
      .toList();
  final gpuSources = sysGpus.isNotEmpty ? sysGpus : hwGpus;

  double gpuPowerSum = 0;
  var hasGpuPower = false;
  final derivedGpus = <DerivedGpu>[];
  for (int i = 0; i < gpuSources.length; i++) {
    final g = gpuSources[i];
    final id = (g['id'] as String?) ?? 'gpu-$i';
    final bus = _asInt(g['bus']);
    final busIdRaw = ((g['bus_id'] as String?) ?? '').trim();
    final stInfo = hwById[id] ??
        (busIdRaw.isNotEmpty ? hwByBusId[busIdRaw.toLowerCase()] : null) ??
        (bus != null ? hwByBus[bus] : null);

    final tempC = _asDouble(g['temp_c']);
    if (tempC != null && (maxTemp == null || tempC > maxTemp)) {
      maxTemp = tempC;
    }
    if (m.online && tempC != null && tempC >= policyLimit) {
      issues.add('$id: 温度过高 (${tempC.round()}°C)');
    }
    final pw = _asDouble(g['power_w']);
    if (pw != null) {
      gpuPowerSum += pw;
      hasGpuPower = true;
    }

    final resolvedBus = bus ?? _asInt(stInfo?['bus']);
    final resolvedBusId = busIdRaw.isNotEmpty
        ? busIdRaw
        : ((stInfo?['bus_id'] as String?) ??
            (resolvedBus != null
                ? '${resolvedBus.toRadixString(16).padLeft(2, '0')}:00.0'
                : ''));
    final rateHS = (resolvedBus != null && gpuRateByBus.containsKey(resolvedBus))
        ? gpuRateByBus[resolvedBus]
        : gpuRateByIdx[i];

    derivedGpus.add(DerivedGpu(
      id: id,
      bus: resolvedBus,
      busId: resolvedBusId,
      vendor: (g['vendor'] as String?) ?? (stInfo?['vendor'] as String?) ?? '',
      subVendor: (g['sub_vendor'] as String?) ?? (stInfo?['sub_vendor'] as String?) ?? '',
      model: (g['model'] as String?) ?? (stInfo?['model'] as String?) ?? 'GPU',
      vbios: (g['vbios'] as String?) ?? (stInfo?['vbios'] as String?) ?? '',
      memType: (g['mem_type'] as String?) ?? (stInfo?['mem_type'] as String?) ?? '',
      memVendor: (g['mem_vendor'] as String?) ?? (stInfo?['mem_vendor'] as String?) ?? '',
      tempC: tempC,
      memTempC: _asDouble(g['mem_temp_c']),
      fanPct: _asDouble(g['fan_pct']),
      powerW: pw,
      powerLimitW: _asDouble(g['power_limit_w']),
      powerMinW: _asDouble(g['power_min_w']) ?? _asDouble(stInfo?['power_min_w']),
      powerDefaultW: _asDouble(g['power_default_w']) ?? _asDouble(stInfo?['power_default_w']),
      powerMaxW: _asDouble(g['power_max_w']) ?? _asDouble(stInfo?['power_max_w']),
      utilPct: _asDouble(g['util_pct']),
      coreMHz: _asInt(g['core_mhz']),
      memMHz: _asInt(g['mem_mhz']),
      vramMB: _asInt(g['vram_mb']) ?? _asInt(stInfo?['vram_mb']),
      hashrateHS: rateHS,
      level: classifyTemp(tempC, limit: policyLimit),
    ));
  }

  final mergedDrivers = <String, String>{};
  final hwDrv = hw?['gpu_drivers'];
  if (hwDrv is Map) {
    hwDrv.forEach((k, v) {
      if (v != null && '$v'.isNotEmpty) mergedDrivers['$k'] = '$v';
    });
  }
  final sysDrv = sys?['gpu_drivers'];
  if (sysDrv is Map) {
    sysDrv.forEach((k, v) {
      if (v != null && '$v'.isNotEmpty) mergedDrivers['$k'] = '$v';
    });
  }
  final gpuDrivers = mergedDrivers.entries.map((e) {
    final low = e.key.toLowerCase();
    return GpuDriverInfo(
      prefix: low.contains('nvidia') ? 'N' : (low.contains('amd') ? 'A' : e.key),
      isAmd: low.contains('amd'),
      version: e.value,
    );
  }).toList();

  final hasBmc = m.bmcConfig != null && m.bmcConfig!['provider'] != null;
  final powerObs = m.powerObservedAt != null ? DateTime.tryParse(m.powerObservedAt!) : null;
  final bmcOnline = hasBmc && powerObs != null && nowUtc.difference(powerObs.toUtc()).inSeconds < 180;
  final bmcWatts = _asDouble(m.power?['watts']);
  final totalPowerW = bmcWatts ?? (hasGpuPower ? gpuPowerSum + (cpuPowerW ?? 0) : cpuPowerW);

  final cpuMap = hw?['cpu'] as Map<String, dynamic>?;
  final logicalCpus = _asInt(sys?['logical_cpus']) ?? _asInt(cpuMap?['logical_cpus']);
  final cpuModel = (cpuMap?['model'] as String?) ?? '待采集';
  final cpuAes = cpuMap?['aes'] == true;

  final loads = (sys?['load'] as List<dynamic>? ?? const [])
      .map(_asDouble)
      .whereType<double>()
      .toList();
  final load1 = loads.isNotEmpty ? loads.first : null;
  final loadSummary = loads.isNotEmpty
      ? loads.map((n) => n.toStringAsFixed(2)).join(' ')
      : '—';

  final nics = (hw?['nics'] as List<dynamic>? ?? const [])
      .whereType<Map<String, dynamic>>()
      .toList();
  final ipsSet = <String>{
    for (final n in nics)
      if ((n['address'] as String?)?.isNotEmpty == true && !(n['address'] as String).startsWith('127.'))
        n['address'] as String,
    for (final a in (sys?['addresses'] as List<dynamic>? ?? const []))
      if ('$a'.isNotEmpty && !'$a'.startsWith('127.')) '$a',
  };
  final macsSet = <String>{
    for (final n in nics)
      if ((n['mac'] as String?)?.isNotEmpty == true && n['mac'] != '00:00:00:00:00:00')
        n['mac'] as String,
  };

  final disks = (hw?['disks'] as List<dynamic>? ?? const [])
      .whereType<Map<String, dynamic>>()
      .toList();
  final diskSummary = disks.isNotEmpty
      ? disks.map((d) {
          final model = (d['model'] as String?) ?? '';
          final totalB = _asInt(d['total_b']);
          final usedB = _asInt(d['used_b']);
          if (model.isNotEmpty) return '$model ${formatBytes(totalB)}';
          return '${d['name'] ?? d['mount'] ?? ''} (${formatBytes(usedB)}/${formatBytes(totalB)})';
        }).join(' · ')
      : '—';

  final memTotal = _asInt(sys?['memory_total_b']) ?? _asInt(hw?['memory_b']);
  final memUsed = _asInt(sys?['memory_used_b']);
  final memSummary = (memTotal != null && memUsed != null)
      ? '${formatBytes(memUsed)} / ${formatBytes(memTotal)}'
      : formatBytes(memTotal);

  final fallbackUp = m.online ? _asDouble(sys?['uptime_sec']) : null;

  return DerivedMachine(
    raw: m,
    id: m.id,
    farmId: m.farmId,
    name: m.name,
    host: m.host,
    groupName: m.groupName.isEmpty ? '未分组' : m.groupName,
    isController: m.isController,
    hasBmc: hasBmc,
    bmcOnline: bmcOnline,
    powerState: m.power?['state'] as String?,
    online: m.online,
    offlineDurationSec: offlineSec,
    minerUptimeSec: minUptime ?? fallbackUp,
    agentVersion: m.agentVersion ?? '—',
    totalHashrateHS: hasHS ? totalHS : null,
    cpuPct: _asDouble(sys?['cpu_pct']),
    cpuTempC: cpuTempC,
    cpuPowerW: cpuPowerW,
    logicalCpus: logicalCpus,
    cpuModel: cpuModel,
    cpuAes: cpuAes,
    load1: load1,
    loadSummary: loadSummary,
    maxTempC: maxTemp,
    tempLevel: classifyTemp(maxTemp, limit: policyLimit),
    powerW: totalPowerW,
    sensorCount: m.sensorCount,
    runningInstances: runningInstances,
    coinRates: coinRates,
    minersSummary: minerNames.join(', '),
    issues: issues,
    hasIssue: issues.isNotEmpty,
    gpuDrivers: gpuDrivers,
    gpus: derivedGpus,
    localIps: ipsSet.toList(),
    macAddrs: macsSet.toList(),
    board: (hw?['board'] as String?) ?? '—',
    bios: (hw?['bios'] as String?) ?? '—',
    osName: (hw?['os'] as String?) ?? 'linux',
    kernel: (hw?['kernel'] as String?) ?? '—',
    diskSummary: diskSummary,
    memSummary: memSummary,
    gpuTempLimit: policyLimit,
  );
}

FarmSummary computeFarmSummary(
  List<DerivedMachine> rows, {
  double ratePerKwh = 0.56,
}) {
  var onlineRigs = 0;
  var issueRigs = 0;
  var totalThreads = 0;
  var totalGpus = 0;
  var gpuRigs = 0;
  var hotGpus = 0;
  var totalPowerW = 0.0;
  var hasPower = false;
  var bmcOnlineCount = 0;
  var runningInstances = 0;

  double? minCpuT, maxCpuT, sumCpuT = 0;
  var cntCpuT = 0;
  double? minGpuT, maxGpuT, sumGpuT = 0;
  var cntGpuT = 0;
  double? minAllT, maxAllT, sumAllT = 0;
  var cntAllT = 0;

  final rateMap = <String, ({String coin, String algorithm, double hs, Set<String> rigs})>{};

  for (final r in rows) {
    if (r.online) onlineRigs++;
    if (r.hasIssue) issueRigs++;
    if (r.logicalCpus != null) totalThreads += r.logicalCpus!;
    if (r.bmcOnline) bmcOnlineCount++;
    runningInstances += r.runningInstances;
    if (r.powerW != null) {
      totalPowerW += r.powerW!;
      hasPower = true;
    }
    if (r.online) {
      if (r.cpuTempC != null) {
        final t = r.cpuTempC!;
        minCpuT = minCpuT == null || t < minCpuT ? t : minCpuT;
        maxCpuT = maxCpuT == null || t > maxCpuT ? t : maxCpuT;
        sumCpuT = (sumCpuT ?? 0) + t;
        cntCpuT++;
        minAllT = minAllT == null || t < minAllT ? t : minAllT;
        maxAllT = maxAllT == null || t > maxAllT ? t : maxAllT;
        sumAllT = (sumAllT ?? 0) + t;
        cntAllT++;
      }
      if (r.gpus.isNotEmpty) {
        gpuRigs++;
        totalGpus += r.gpus.length;
        for (final g in r.gpus) {
          if (g.tempC != null) {
            final t = g.tempC!;
            if (t >= r.gpuTempLimit) hotGpus++;
            minGpuT = minGpuT == null || t < minGpuT ? t : minGpuT;
            maxGpuT = maxGpuT == null || t > maxGpuT ? t : maxGpuT;
            sumGpuT = (sumGpuT ?? 0) + t;
            cntGpuT++;
            minAllT = minAllT == null || t < minAllT ? t : minAllT;
            maxAllT = maxAllT == null || t > maxAllT ? t : maxAllT;
            sumAllT = (sumAllT ?? 0) + t;
            cntAllT++;
          }
        }
      }
    }
    for (final cr in r.coinRates) {
      final key = '${cr.coin}|${cr.algorithm}';
      final prev = rateMap[key];
      if (prev == null) {
        rateMap[key] = (coin: cr.coin, algorithm: cr.algorithm, hs: cr.hs, rigs: {r.id});
      } else {
        prev.rigs.add(r.id);
        rateMap[key] = (coin: cr.coin, algorithm: cr.algorithm, hs: prev.hs + cr.hs, rigs: prev.rigs);
      }
    }
  }

  final rateCards = rateMap.values
      .map((v) => FarmRateCard(coin: v.coin, algorithm: v.algorithm, hs: v.hs, rigs: v.rigs.length))
      .toList()
    ..sort((a, b) {
      final c = b.rigs.compareTo(a.rigs);
      return c != 0 ? c : b.hs.compareTo(a.hs);
    });

  return FarmSummary(
    totalRigs: rows.length,
    onlineRigs: onlineRigs,
    offlineRigs: rows.length - onlineRigs,
    issueRigs: issueRigs,
    totalThreads: totalThreads,
    totalGpus: totalGpus,
    gpuRigs: gpuRigs,
    hotGpus: hotGpus,
    minCpuTempC: minCpuT,
    maxCpuTempC: maxCpuT,
    avgCpuTempC: cntCpuT > 0 ? sumCpuT! / cntCpuT : null,
    minGpuTempC: minGpuT,
    maxGpuTempC: maxGpuT,
    avgGpuTempC: cntGpuT > 0 ? sumGpuT! / cntGpuT : null,
    minTempC: minAllT,
    maxTempC: maxAllT,
    avgTempC: cntAllT > 0 ? sumAllT! / cntAllT : null,
    totalPowerW: totalPowerW,
    hasPower: hasPower,
    dailyCostCny: hasPower ? (totalPowerW / 1000.0) * 24.0 * ratePerKwh : null,
    bmcOnlineCount: bmcOnlineCount,
    runningInstances: runningInstances,
    rateCards: rateCards,
  );
}

String formatDuration(num? totalSec) {
  if (totalSec == null || !totalSec.isFinite || totalSec < 0) return '—';
  final s = totalSec.floor();
  final d = s ~/ 86400;
  final h = (s % 86400) ~/ 3600;
  final m = (s % 3600) ~/ 60;
  final rem = s % 60;
  if (d > 0) return '${d}d ${h}h';
  if (h > 0) return '${h}h ${m}m';
  if (m > 0) return '${m}m ${rem}s';
  return '${rem}s';
}

String formatHashrate(double? hs) {
  if (hs == null || !hs.isFinite) return '—';
  if (hs >= 1e12) return '${(hs / 1e12).toStringAsFixed(2)} TH/s';
  if (hs >= 1e9) return '${(hs / 1e9).toStringAsFixed(2)} GH/s';
  if (hs >= 1e6) return '${(hs / 1e6).toStringAsFixed(2)} MH/s';
  if (hs >= 1e3) return '${(hs / 1e3).toStringAsFixed(2)} KH/s';
  return '${hs.toStringAsFixed(1)} H/s';
}

String formatBytes(int? bytes) {
  if (bytes == null || bytes < 0) return '—';
  const k = 1024.0;
  if (bytes >= k * k * k * k) return '${(bytes / (k * k * k * k)).toStringAsFixed(2)} TiB';
  if (bytes >= k * k * k) return '${(bytes / (k * k * k)).toStringAsFixed(1)} GiB';
  if (bytes >= k * k) return '${(bytes / (k * k)).toStringAsFixed(0)} MiB';
  if (bytes >= k) return '${(bytes / k).toStringAsFixed(0)} KiB';
  return '$bytes B';
}
