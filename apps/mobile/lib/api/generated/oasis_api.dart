// Generated-aligned typed Dart API client for Oasis Control Plane OpenAPI 3.1.
import 'package:dio/dio.dart';

class DeviceTokens {
  final String deviceSessionId;
  final String accessToken;
  final DateTime accessExpiresAt;
  final String refreshToken;
  final DateTime refreshExpiresAt;
  final String role;

  const DeviceTokens({
    required this.deviceSessionId,
    required this.accessToken,
    required this.accessExpiresAt,
    required this.refreshToken,
    required this.refreshExpiresAt,
    this.role = 'admin',
  });

  factory DeviceTokens.fromJson(Map<String, dynamic> json) {
    final user = json['user'] as Map<String, dynamic>?;
    final rawRole = (user?['role'] as String?)?.trim().toLowerCase();
    return DeviceTokens(
      deviceSessionId: (json['device_session_id'] as String?) ?? '',
      accessToken: (json['access_token'] as String?) ?? '',
      accessExpiresAt: DateTime.tryParse('${json['access_expires_at']}') ??
          DateTime.now().toUtc(),
      refreshToken: (json['refresh_token'] as String?) ?? '',
      refreshExpiresAt: DateTime.tryParse('${json['refresh_expires_at']}') ??
          DateTime.now().toUtc(),
      role: (rawRole != null && rawRole.isNotEmpty) ? rawRole : 'admin',
    );
  }
}

class FarmModel {
  final String id;
  final String name;
  final String farmHash;
  final String timezone;
  final double electricityPrice;
  final String currency;

  const FarmModel({
    required this.id,
    required this.name,
    required this.farmHash,
    required this.timezone,
    required this.electricityPrice,
    required this.currency,
  });

  factory FarmModel.fromJson(Map<String, dynamic> json) => FarmModel(
        id: (json['id'] as String?) ?? '',
        name: (json['name'] as String?) ?? '默认矿场',
        farmHash: (json['farm_hash'] as String?) ?? '',
        timezone: (json['timezone'] as String?) ?? 'Asia/Shanghai',
        electricityPrice: ((json['electricity_price_kwh'] ??
                    json['electricity_price']) as num?)
                ?.toDouble() ??
            0.56,
        currency: (json['currency'] as String?) ?? 'CNY',
      );
}

class MachineSummary {
  final String id;
  final String farmId;
  final String name;
  final String host;
  final String groupName;
  final bool isController;
  final bool hasBmcSecret;
  final Map<String, dynamic>? bmcConfig;
  final Map<String, dynamic>? policy;
  final String? ocTemplateId;
  final Map<String, dynamic>? ocProfile;
  final Map<String, dynamic>? autofan;
  final bool online;
  final DateTime? offlineSince;
  final DateTime? lastOnlineAt;
  final String offlineReason;
  final String? agentVersion;
  final String? lastError;
  final int sensorCount;
  final Map<String, dynamic>? hardware;
  final Map<String, dynamic>? system;
  final List<dynamic>? mining;
  final Map<String, dynamic>? power;
  final Map<String, dynamic>? sensors;
  final String? powerObservedAt;

  const MachineSummary({
    required this.id,
    this.farmId = '',
    required this.name,
    required this.host,
    required this.groupName,
    this.isController = false,
    this.hasBmcSecret = false,
    this.bmcConfig,
    this.policy,
    this.ocTemplateId,
    this.ocProfile,
    this.autofan,
    required this.online,
    this.offlineSince,
    this.lastOnlineAt,
    required this.offlineReason,
    this.agentVersion,
    this.lastError,
    required this.sensorCount,
    this.hardware,
    this.system,
    this.mining,
    this.power,
    this.sensors,
    this.powerObservedAt,
  });

  factory MachineSummary.fromJson(Map<String, dynamic> json) {
    final st = (json['status'] as Map<String, dynamic>?) ?? const {};
    return MachineSummary(
      id: (json['id'] as String?) ?? '',
      farmId: (json['farm_id'] as String?) ?? '',
      name: (json['name'] as String?) ?? '',
      host: (json['host'] as String?) ?? '',
      groupName: (json['group_name'] as String?) ?? '',
      isController: (json['is_controller'] as bool?) ?? false,
      hasBmcSecret: (json['has_bmc_secret'] as bool?) ?? false,
      bmcConfig: json['bmc_config'] as Map<String, dynamic>?,
      policy: json['policy'] as Map<String, dynamic>?,
      ocTemplateId: json['oc_template_id'] as String?,
      ocProfile: json['oc_profile'] as Map<String, dynamic>?,
      autofan: json['autofan'] as Map<String, dynamic>?,
      online: (st['online'] as bool?) ?? false,
      offlineSince: st['offline_since'] != null
          ? DateTime.tryParse('${st['offline_since']}')
          : null,
      lastOnlineAt: st['last_online_at'] != null
          ? DateTime.tryParse('${st['last_online_at']}')
          : null,
      offlineReason: (st['offline_reason'] as String?) ?? 'never_connected',
      agentVersion: st['agent_version'] as String?,
      lastError: st['last_error'] as String?,
      sensorCount: (st['sensor_count'] as num?)?.toInt() ?? 0,
      hardware: st['hardware'] as Map<String, dynamic>?,
      system: st['system'] as Map<String, dynamic>?,
      mining: st['mining'] as List<dynamic>?,
      power: st['power'] as Map<String, dynamic>?,
      sensors: st['sensors'] as Map<String, dynamic>?,
      powerObservedAt: st['power_observed_at'] as String?,
    );
  }
}

class OCTemplateModel {
  final String id;
  final String farmId;
  final String name;
  final String description;
  final Map<String, dynamic> config;
  final int version;

  const OCTemplateModel({
    required this.id,
    required this.farmId,
    required this.name,
    required this.description,
    required this.config,
    required this.version,
  });

  factory OCTemplateModel.fromJson(Map<String, dynamic> json) => OCTemplateModel(
        id: (json['id'] as String?) ?? '',
        farmId: (json['farm_id'] as String?) ?? '',
        name: (json['name'] as String?) ?? '',
        description: (json['description'] as String?) ?? '',
        config: (json['config'] as Map<String, dynamic>?) ?? const {},
        version: (json['version'] as num?)?.toInt() ?? 1,
      );
}

class MinerReleaseModel {
  final String version;
  final String url;
  final String executable;
  final String sha256;

  const MinerReleaseModel({
    required this.version,
    required this.url,
    this.executable = '',
    this.sha256 = '',
  });

  factory MinerReleaseModel.fromJson(Map<String, dynamic> json) =>
      MinerReleaseModel(
        version: (json['version'] as String?) ?? '',
        url: (json['url'] as String?) ?? '',
        executable: (json['executable'] as String?) ?? '',
        sha256: (json['sha256'] as String?) ?? '',
      );
}

class AdapterInfoModel {
  final String id;
  final String name;
  final bool supportsMultiPool;
  final List<MinerReleaseModel> releases;

  const AdapterInfoModel({
    required this.id,
    required this.name,
    this.supportsMultiPool = true,
    this.releases = const [],
  });

  factory AdapterInfoModel.fromJson(Map<String, dynamic> json) =>
      AdapterInfoModel(
        id: (json['id'] as String?) ?? '',
        name: (json['name'] as String?) ?? '',
        supportsMultiPool: (json['supports_multi_pool'] as bool?) ?? true,
        releases: ((json['releases'] as List<dynamic>?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(MinerReleaseModel.fromJson)
            .toList(),
      );
}

class PoolServerModel {
  final String region;
  final String url;
  final bool ssl;
  final int port;

  const PoolServerModel({
    required this.region,
    required this.url,
    this.ssl = false,
    this.port = 0,
  });

  factory PoolServerModel.fromJson(Map<String, dynamic> json) => PoolServerModel(
        region: (json['region'] as String?) ?? '',
        url: (json['url'] as String?) ?? '',
        ssl: (json['ssl'] as bool?) ?? false,
        port: (json['port'] as num?)?.toInt() ?? 0,
      );
}

class PoolPresetModel {
  final String id;
  final String name;
  final String coin;
  final String algorithm;
  final List<PoolServerModel> servers;

  const PoolPresetModel({
    required this.id,
    required this.name,
    required this.coin,
    this.algorithm = '',
    this.servers = const [],
  });

  factory PoolPresetModel.fromJson(Map<String, dynamic> json) => PoolPresetModel(
        id: (json['id'] as String?) ?? '',
        name: (json['name'] as String?) ?? '',
        coin: (json['coin'] as String?) ?? '',
        algorithm: (json['algorithm'] as String?) ?? '',
        servers: ((json['servers'] as List<dynamic>?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(PoolServerModel.fromJson)
            .toList(),
      );
}

class FlightTaskModel {
  final String instance;
  final int ordinal;
  final String walletId;
  final String adapter;
  final String minerName;
  final String minerVersion;
  final String minerUrl;
  final String minerSha256;
  final String minerExecutable;
  final String algorithm;
  final String walletTemplate;
  final String password;
  final int? threads;
  final String cpus;
  final int? apiPort;
  final List<String> extraArgs;
  final List<String> poolUrls;
  final String customUserConfig;
  final Map<String, dynamic> rawMiner;
  final Map<String, dynamic> rawConfig;

  const FlightTaskModel({
    required this.instance,
    this.ordinal = 0,
    required this.walletId,
    required this.adapter,
    required this.minerName,
    this.minerVersion = '',
    this.minerUrl = '',
    this.minerSha256 = '',
    this.minerExecutable = '',
    required this.algorithm,
    this.walletTemplate = '',
    this.password = '',
    this.threads,
    this.cpus = '',
    this.apiPort,
    this.extraArgs = const [],
    required this.poolUrls,
    required this.customUserConfig,
    this.rawMiner = const {},
    this.rawConfig = const {},
  });

  factory FlightTaskModel.fromJson(Map<String, dynamic> json) {
    final miner = (json['miner'] as Map<String, dynamic>?) ?? const {};
    final cfg = (json['config'] as Map<String, dynamic>?) ?? const {};
    final rawPort = (cfg['api_port'] as num?)?.toInt();
    return FlightTaskModel(
      instance: (json['instance'] as String?) ?? 'default',
      ordinal: (json['ordinal'] as num?)?.toInt() ?? 0,
      walletId: (json['wallet_id'] as String?) ?? '',
      adapter: (miner['adapter'] as String?) ?? '',
      minerName:
          (miner['name'] as String?) ?? (miner['adapter'] as String?) ?? '',
      minerVersion: (miner['version'] as String?) ?? '',
      minerUrl: (miner['url'] as String?) ?? '',
      minerSha256: (miner['sha256'] as String?) ?? '',
      minerExecutable: (miner['executable'] as String?) ?? '',
      algorithm: (cfg['algorithm'] as String?) ?? '',
      walletTemplate: (cfg['wallet_template'] as String?) ?? '',
      password: (cfg['password'] as String?) ?? '',
      threads: (cfg['threads'] as num?)?.toInt(),
      cpus: (cfg['cpus'] as String?) ?? '',
      apiPort: (rawPort != null && rawPort > 0) ? rawPort : null,
      extraArgs: ((cfg['extra_args'] as List<dynamic>?) ?? const [])
          .map((e) => '$e')
          .toList(),
      poolUrls: ((json['pool_urls'] as List<dynamic>?) ?? const [])
          .map((e) => '$e')
          .toList(),
      customUserConfig: (cfg['custom_user_config'] as String?) ?? '',
      rawMiner: Map<String, dynamic>.from(miner),
      rawConfig: Map<String, dynamic>.from(cfg),
    );
  }

  /// Merges edited fields onto the original [rawMiner] / [rawConfig] maps so
  /// advanced fields like `user_config` or `capabilities` survive round-trips.
  Map<String, dynamic> toJson({int? ordinalOverride}) {
    final miner = Map<String, dynamic>.from(rawMiner);
    miner['adapter'] = adapter.trim();
    miner['name'] =
        minerName.trim().isNotEmpty ? minerName.trim() : adapter.trim();
    miner['version'] = minerVersion.trim();
    miner['url'] = minerUrl.trim();
    if (minerSha256.trim().isNotEmpty) {
      miner['sha256'] = minerSha256.trim();
    } else {
      miner.remove('sha256');
    }
    if (minerExecutable.trim().isNotEmpty) {
      miner['executable'] = minerExecutable.trim();
    } else {
      miner.remove('executable');
    }

    final cfg = Map<String, dynamic>.from(rawConfig);
    void setOrRemoveString(String key, String value) {
      final v = value.trim();
      if (v.isNotEmpty) {
        cfg[key] = v;
      } else {
        cfg.remove(key);
      }
    }

    setOrRemoveString('algorithm', algorithm);
    setOrRemoveString('wallet_template', walletTemplate);
    setOrRemoveString('password', password);
    if (threads != null && threads! > 0) {
      cfg['threads'] = threads;
    } else {
      cfg.remove('threads');
    }
    setOrRemoveString('cpus', cpus);
    if (apiPort != null && apiPort! > 0) {
      cfg['api_port'] = apiPort;
    } else {
      cfg.remove('api_port');
    }
    if (extraArgs.isNotEmpty) {
      cfg['extra_args'] = extraArgs;
    } else {
      cfg.remove('extra_args');
    }
    if (customUserConfig.trim().isNotEmpty) {
      cfg['custom_user_config'] = customUserConfig;
    } else {
      cfg.remove('custom_user_config');
    }

    return {
      'instance': instance.trim(),
      'ordinal': ordinalOverride ?? ordinal,
      'wallet_id': walletId.trim(),
      'miner': miner,
      'pool_urls': poolUrls.map((e) => e.trim()).where((e) => e.isNotEmpty).toList(),
      'config': cfg,
    };
  }
}

class FlightSheetModel {
  final String id;
  final String name;
  final int version;
  final List<FlightTaskModel> tasks;
  final String updatedAt;

  const FlightSheetModel({
    required this.id,
    required this.name,
    required this.version,
    required this.tasks,
    required this.updatedAt,
  });

  factory FlightSheetModel.fromJson(Map<String, dynamic> json) =>
      FlightSheetModel(
        id: (json['id'] as String?) ?? '',
        name: (json['name'] as String?) ?? '',
        version: (json['version'] as num?)?.toInt() ?? 1,
        tasks: ((json['tasks'] as List<dynamic>?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(FlightTaskModel.fromJson)
            .toList(),
        updatedAt: (json['updated_at'] as String?) ?? '',
      );
}

class ScheduleModel {
  final String id;
  final String farmId;
  final String name;
  final bool enabled;
  final String cronExpr;
  final String actionKind;
  final Map<String, dynamic> action;
  final List<String> targetMachineIds;
  final String? lastStatus;
  final String? lastRunAt;
  final String? lastJobId;
  final String? lastError;

  const ScheduleModel({
    required this.id,
    required this.farmId,
    required this.name,
    required this.enabled,
    required this.cronExpr,
    required this.actionKind,
    required this.action,
    required this.targetMachineIds,
    this.lastStatus,
    this.lastRunAt,
    this.lastJobId,
    this.lastError,
  });

  factory ScheduleModel.fromJson(Map<String, dynamic> json) => ScheduleModel(
        id: (json['id'] as String?) ?? '',
        farmId: (json['farm_id'] as String?) ?? '',
        name: (json['name'] as String?) ?? '',
        enabled: (json['enabled'] as bool?) ?? false,
        cronExpr: (json['cron_expr'] as String?) ?? '',
        actionKind: (json['action_kind'] as String?) ?? 'command',
        action: (json['action'] as Map<String, dynamic>?) ?? const {},
        targetMachineIds:
            ((json['target_machine_ids'] as List<dynamic>?) ?? const [])
                .map((e) => '$e')
                .toList(),
        lastStatus: json['last_status'] as String?,
        lastRunAt: json['last_run_at'] as String?,
        lastJobId: json['last_job_id'] as String?,
        lastError: json['last_error'] as String?,
      );
}

class JobTargetModel {
  final String id;
  final String machineId;
  final String machineName;
  final String status;
  final String output;
  final String error;

  const JobTargetModel({
    required this.id,
    required this.machineId,
    required this.machineName,
    required this.status,
    required this.output,
    required this.error,
  });

  factory JobTargetModel.fromJson(Map<String, dynamic> json) => JobTargetModel(
        id: (json['id'] as String?) ?? '',
        machineId: (json['machine_id'] as String?) ?? '',
        machineName: (json['machine_name'] as String?) ?? '',
        status: (json['status'] as String?) ?? '',
        output: (json['output'] as String?) ?? '',
        error: (json['error'] as String?) ?? '',
      );
}

class JobModel {
  final String id;
  final String kind;
  final String status;
  final String actorName;
  final String createdAt;
  final List<JobTargetModel> targets;

  const JobModel({
    required this.id,
    required this.kind,
    required this.status,
    required this.actorName,
    required this.createdAt,
    required this.targets,
  });

  factory JobModel.fromJson(Map<String, dynamic> json) => JobModel(
        id: (json['id'] as String?) ?? '',
        kind: (json['kind'] as String?) ?? '',
        status: (json['status'] as String?) ?? '',
        actorName: (json['actor_name'] as String?) ?? '',
        createdAt: (json['created_at'] as String?) ?? '',
        targets: ((json['targets'] as List<dynamic>?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(JobTargetModel.fromJson)
            .toList(),
      );
}

class BMCSensorModel {
  final String name;
  final String reading;
  final String unit;
  final String health;

  const BMCSensorModel({
    required this.name,
    required this.reading,
    required this.unit,
    required this.health,
  });

  factory BMCSensorModel.fromJson(Map<String, dynamic> json) => BMCSensorModel(
        name: (json['name'] as String?) ?? '—',
        reading: json['reading'] != null ? '${json['reading']}' : '—',
        unit: (json['unit'] as String?) ?? '',
        health: (json['health'] as String?) ?? '',
      );
}

class AlertRuleModel {
  final bool enabled;
  final int machineOfflineSec;
  final int gpuTempLimitC;
  final int cooldownSec;
  final bool minerFaultEnabled;
  final bool notifyOnlineRecover;
  final String quietHoursStart;
  final String quietHoursEnd;
  final String timezone;

  const AlertRuleModel({
    required this.enabled,
    required this.machineOfflineSec,
    required this.gpuTempLimitC,
    required this.cooldownSec,
    required this.minerFaultEnabled,
    required this.notifyOnlineRecover,
    required this.quietHoursStart,
    required this.quietHoursEnd,
    required this.timezone,
  });

  AlertRuleModel copyWith({
    bool? enabled,
    int? machineOfflineSec,
    int? gpuTempLimitC,
    int? cooldownSec,
    bool? minerFaultEnabled,
    bool? notifyOnlineRecover,
    String? quietHoursStart,
    String? quietHoursEnd,
    String? timezone,
  }) =>
      AlertRuleModel(
        enabled: enabled ?? this.enabled,
        machineOfflineSec: machineOfflineSec ?? this.machineOfflineSec,
        gpuTempLimitC: gpuTempLimitC ?? this.gpuTempLimitC,
        cooldownSec: cooldownSec ?? this.cooldownSec,
        minerFaultEnabled: minerFaultEnabled ?? this.minerFaultEnabled,
        notifyOnlineRecover: notifyOnlineRecover ?? this.notifyOnlineRecover,
        quietHoursStart: quietHoursStart ?? this.quietHoursStart,
        quietHoursEnd: quietHoursEnd ?? this.quietHoursEnd,
        timezone: timezone ?? this.timezone,
      );

  factory AlertRuleModel.fromJson(Map<String, dynamic> json) => AlertRuleModel(
        enabled: (json['enabled'] as bool?) ?? true,
        machineOfflineSec: (json['machine_offline_sec'] as num?)?.toInt() ?? 20,
        gpuTempLimitC: (json['gpu_temp_limit_c'] as num?)?.toInt() ?? 85,
        cooldownSec: (json['cooldown_sec'] as num?)?.toInt() ?? 300,
        minerFaultEnabled: (json['miner_fault_enabled'] as bool?) ?? true,
        notifyOnlineRecover: (json['notify_online_recover'] as bool?) ?? true,
        quietHoursStart: (json['quiet_hours_start'] as String?) ?? '',
        quietHoursEnd: (json['quiet_hours_end'] as String?) ?? '',
        timezone: (json['timezone'] as String?) ?? 'Asia/Shanghai',
      );

  Map<String, dynamic> toJson() => {
        'enabled': enabled,
        'machine_offline_sec': machineOfflineSec,
        'gpu_temp_limit_c': gpuTempLimitC,
        'cooldown_sec': cooldownSec,
        'miner_fault_enabled': minerFaultEnabled,
        'notify_online_recover': notifyOnlineRecover,
        'quiet_hours_start': quietHoursStart,
        'quiet_hours_end': quietHoursEnd,
        'timezone': timezone,
      };
}

class AlertDeliveryModel {
  final String id;
  final String code;
  final String platform;
  final String status;
  final int machineCount;
  final Map<String, dynamic> payload;
  final String error;
  final String createdAt;

  const AlertDeliveryModel({
    required this.id,
    required this.code,
    required this.platform,
    required this.status,
    required this.machineCount,
    this.payload = const {},
    this.error = '',
    required this.createdAt,
  });

  String get dedupId {
    final raw = (payload['delivery_id'] as String?)?.trim() ?? '';
    return raw.isNotEmpty ? raw : id;
  }

  String get eventKind {
    final c = code.toLowerCase();
    if (c.contains('online') || c.contains('recover')) return 'recovered';
    if (c.contains('overheat') || c.contains('temp')) return 'overheat';
    if (c.contains('fault') || c.contains('error')) return 'fault';
    if (c.contains('offline')) return 'offline';
    return 'info';
  }

  String get title {
    final raw = (payload['title'] as String?)?.trim() ?? '';
    if (raw.isNotEmpty) return raw;
    return switch (eventKind) {
      'recovered' => '矿机恢复上线',
      'overheat' => 'GPU 高温告警',
      'fault' => '矿工故障',
      'offline' => '矿机离线',
      _ => code.isEmpty ? 'Oasis 通知' : code,
    };
  }

  String get body {
    final raw = (payload['body'] as String?)?.trim() ?? '';
    if (raw.isNotEmpty) return raw;
    if (machineCount > 0) return '涉及 $machineCount 台矿机';
    return error.isNotEmpty ? error : '状态：$status';
  }

  String get route => (payload['route'] as String?)?.trim() ?? '';

  factory AlertDeliveryModel.fromJson(Map<String, dynamic> json) =>
      AlertDeliveryModel(
        id: (json['id'] as String?) ?? '',
        code: (json['code'] as String?) ?? '',
        platform: (json['platform'] as String?) ?? '',
        status: (json['status'] as String?) ?? '',
        machineCount: ((json['machine_ids'] as List<dynamic>?) ?? const []).length,
        payload: (json['payload'] as Map<String, dynamic>?) ?? const {},
        error: (json['error'] as String?) ?? '',
        createdAt: (json['created_at'] as String?) ?? '',
      );
}

class WalletModel {
  final String id;
  final String name;
  final String coinId;
  final String coinSymbol;
  final String address;
  final Map<String, dynamic> extra;
  final int revision;

  const WalletModel({
    required this.id,
    required this.name,
    required this.coinId,
    required this.coinSymbol,
    required this.address,
    this.extra = const {},
    this.revision = 1,
  });

  String get note => (extra['notes'] as String?) ?? '';
  String get source => (extra['source'] as String?) ?? '';

  factory WalletModel.fromJson(Map<String, dynamic> json) => WalletModel(
        id: (json['id'] as String?) ?? '',
        name: (json['name'] as String?) ?? '',
        coinId: (json['coin_id'] as String?) ?? '',
        coinSymbol: (json['coin_symbol'] as String?) ?? '',
        address: (json['address'] as String?) ?? '',
        extra: (json['extra'] as Map<String, dynamic>?) ?? const {},
        revision: (json['revision'] as num?)?.toInt() ?? 1,
      );
}

class MachineEventModel {
  final String id;
  final String machineId;
  final String at;
  final String level;
  final String source;
  final String code;
  final String message;
  final String? instance;

  const MachineEventModel({
    required this.id,
    required this.machineId,
    required this.at,
    required this.level,
    required this.source,
    required this.code,
    required this.message,
    this.instance,
  });

  factory MachineEventModel.fromJson(Map<String, dynamic> json) =>
      MachineEventModel(
        id: (json['id'] as String?) ?? '',
        machineId: (json['machine_id'] as String?) ?? '',
        at: (json['at'] as String?) ?? '',
        level: (json['level'] as String?) ?? 'info',
        source: (json['source'] as String?) ?? 'agent',
        code: (json['code'] as String?) ?? '',
        message: (json['message'] as String?) ?? '',
        instance: json['instance'] as String?,
      );
}

class HistorySample {
  final String observedAt;
  final dynamic data;

  const HistorySample({required this.observedAt, required this.data});

  factory HistorySample.fromJson(Map<String, dynamic> json) => HistorySample(
        observedAt: (json['observed_at'] as String?) ?? '',
        data: json['data'],
      );
}

class RegisteredPushDeviceModel {
  final String platform;
  final bool apnsSandbox;
  final String tokenPrefix;

  const RegisteredPushDeviceModel({
    required this.platform,
    required this.apnsSandbox,
    required this.tokenPrefix,
  });

  factory RegisteredPushDeviceModel.fromJson(Map<String, dynamic> json) =>
      RegisteredPushDeviceModel(
        platform: (json['platform'] as String?) ?? '',
        apnsSandbox: (json['apns_sandbox'] as bool?) ?? false,
        tokenPrefix: (json['token_prefix'] as String?) ?? '',
      );
}

class AlertChannelsModel {
  final bool apnsConfigured;
  final String apnsBundleId;
  final bool fcmConfigured;
  final String fcmProjectId;
  final bool proxyConfigured;
  final List<RegisteredPushDeviceModel> registeredDevices;

  const AlertChannelsModel({
    required this.apnsConfigured,
    this.apnsBundleId = '',
    required this.fcmConfigured,
    this.fcmProjectId = '',
    required this.proxyConfigured,
    this.registeredDevices = const [],
  });

  factory AlertChannelsModel.fromJson(Map<String, dynamic> json) =>
      AlertChannelsModel(
        apnsConfigured: (json['apns_configured'] as bool?) ?? false,
        apnsBundleId: (json['apns_bundle_id'] as String?) ?? '',
        fcmConfigured: (json['fcm_configured'] as bool?) ?? false,
        fcmProjectId: (json['fcm_project_id'] as String?) ?? '',
        proxyConfigured: (json['proxy_configured'] as bool?) ?? false,
        registeredDevices:
            ((json['registered_devices'] as List<dynamic>?) ?? const [])
                .whereType<Map<String, dynamic>>()
                .map(RegisteredPushDeviceModel.fromJson)
                .toList(),
      );
}

class DeviceSessionModel {
  final String id;
  final String deviceName;
  final String platform;
  final String lastSeenAt;

  const DeviceSessionModel({
    required this.id,
    required this.deviceName,
    required this.platform,
    required this.lastSeenAt,
  });

  factory DeviceSessionModel.fromJson(Map<String, dynamic> json) =>
      DeviceSessionModel(
        id: (json['id'] as String?) ?? '',
        deviceName: (json['device_name'] as String?) ?? '',
        platform: (json['platform'] as String?) ?? '',
        lastSeenAt: (json['last_seen_at'] as String?) ?? '',
      );
}

class FleetHistoryPoint {
  final DateTime at;
  final double hs;
  final int rigs;

  const FleetHistoryPoint({
    required this.at,
    required this.hs,
    required this.rigs,
  });

  factory FleetHistoryPoint.fromJson(Map<String, dynamic> json) =>
      FleetHistoryPoint(
        at: DateTime.tryParse('${json['at']}') ?? DateTime.now().toUtc(),
        hs: (json['hs'] as num?)?.toDouble() ?? 0,
        rigs: (json['rigs'] as num?)?.toInt() ?? 0,
      );
}

class FleetHistoryCoin {
  final String coin;
  final String algorithm;
  final double currentHs;
  final int rigs;
  final bool isGpu;

  const FleetHistoryCoin({
    required this.coin,
    this.algorithm = '',
    required this.currentHs,
    required this.rigs,
    this.isGpu = false,
  });

  factory FleetHistoryCoin.fromJson(Map<String, dynamic> json) =>
      FleetHistoryCoin(
        coin: (json['coin'] as String?) ?? '',
        algorithm: (json['algorithm'] as String?) ?? '',
        currentHs: (json['current_hs'] as num?)?.toDouble() ?? 0,
        rigs: (json['rigs'] as num?)?.toInt() ?? 0,
        isGpu: (json['is_gpu'] as bool?) ?? false,
      );
}

class FleetHistoryModel {
  final int hours;
  final String coin;
  final String algorithm;
  final double currentHs;
  final double avgHs;
  final double minHs;
  final double maxHs;
  final double deltaPct;
  final List<FleetHistoryCoin> coins;
  final List<FleetHistoryPoint> points;

  const FleetHistoryModel({
    required this.hours,
    this.coin = '',
    this.algorithm = '',
    this.currentHs = 0,
    this.avgHs = 0,
    this.minHs = 0,
    this.maxHs = 0,
    this.deltaPct = 0,
    this.coins = const [],
    this.points = const [],
  });

  factory FleetHistoryModel.fromJson(Map<String, dynamic> json) =>
      FleetHistoryModel(
        hours: (json['hours'] as num?)?.toInt() ?? 24,
        coin: (json['coin'] as String?) ?? '',
        algorithm: (json['algorithm'] as String?) ?? '',
        currentHs: (json['current_hs'] as num?)?.toDouble() ?? 0,
        avgHs: (json['avg_hs'] as num?)?.toDouble() ?? 0,
        minHs: (json['min_hs'] as num?)?.toDouble() ?? 0,
        maxHs: (json['max_hs'] as num?)?.toDouble() ?? 0,
        deltaPct: (json['delta_pct'] as num?)?.toDouble() ?? 0,
        coins: ((json['coins'] as List<dynamic>?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(FleetHistoryCoin.fromJson)
            .toList(),
        points: ((json['points'] as List<dynamic>?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(FleetHistoryPoint.fromJson)
            .toList(),
      );
}

class OasisApiClient {
  final Dio dio;
  const OasisApiClient(this.dio);

  Future<DeviceTokens> deviceLogin({
    required String username,
    required String password,
    required String deviceName,
    required String platform,
  }) async {
    final res = await dio.post('/api/v1/auth/device/login', data: {
      'username': username,
      'password': password,
      'device_name': deviceName,
      'platform': platform,
    });
    return DeviceTokens.fromJson(res.data as Map<String, dynamic>);
  }

  Future<DeviceTokens> deviceRefresh(String refreshToken) async {
    final res = await dio.post('/api/v1/auth/device/refresh', data: {
      'refresh_token': refreshToken,
    });
    return DeviceTokens.fromJson(res.data as Map<String, dynamic>);
  }

  Future<void> deviceLogout() async {
    await dio.post('/api/v1/auth/device/logout');
  }

  Future<String> getCurrentRole() async {
    final res = await dio.get('/api/v1/auth/me');
    final body = res.data as Map<String, dynamic>?;
    final raw = (body?['role'] as String?)?.trim().toLowerCase();
    return (raw != null && raw.isNotEmpty) ? raw : 'admin';
  }

  Future<void> upsertPushToken({
    required String platform,
    required String pushToken,
    bool apnsSandbox = false,
  }) async {
    await dio.put('/api/v1/auth/devices/current/push-token', data: {
      'platform': platform,
      'push_token': pushToken,
      'apns_sandbox': apnsSandbox,
    });
  }

  Future<FleetHistoryModel> getFleetHistory({
    String? farmId,
    String? coin,
    int hours = 24,
    int limit = 96,
  }) async {
    final res = await dio.get('/api/v1/telemetry/history', queryParameters: {
      if (farmId != null && farmId.isNotEmpty) 'farm_id': farmId,
      if (coin != null && coin.isNotEmpty) 'coin': coin,
      'hours': hours,
      'limit': limit,
    });
    return FleetHistoryModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<List<FarmModel>> listFarms() async {
    final res = await dio.get('/api/v1/farms');
    final body = res.data as Map<String, dynamic>;
    final list = (body['farms'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(FarmModel.fromJson)
        .toList();
  }

  Future<FarmModel> rotateFarmHash(String farmId) async {
    final res = await dio.post('/api/v1/farms/$farmId/rotate-hash');
    return FarmModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<List<MachineSummary>> getTelemetry() async {
    final res = await dio.get('/api/v1/telemetry');
    final body = res.data as Map<String, dynamic>;
    final list = (body['machines'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(MachineSummary.fromJson)
        .toList();
  }

  Future<MachineSummary> getMachine(String id) async {
    final res = await dio.get('/api/v1/machines/$id');
    return MachineSummary.fromJson(res.data as Map<String, dynamic>);
  }

  Future<String> getInstanceLog(String machineId, String instance) async {
    final res =
        await dio.get('/api/v1/machines/$machineId/instances/$instance/log');
    final body = res.data as Map<String, dynamic>;
    return (body['log'] as String?) ?? '';
  }

  Future<List<OCTemplateModel>> listOCTemplates({String? farmId}) async {
    final res = await dio.get(
      '/api/v1/oc-templates',
      queryParameters: (farmId != null && farmId.isNotEmpty)
          ? {'farm_id': farmId}
          : null,
    );
    final body = res.data as Map<String, dynamic>;
    final list = (body['templates'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(OCTemplateModel.fromJson)
        .toList();
  }

  Future<Map<String, dynamic>> updateMachineOC(
    String machineId, {
    String? templateId,
    required Map<String, dynamic> profile,
    bool applyNow = true,
  }) async {
    final res = await dio.put('/api/v1/machines/$machineId/oc', data: {
      if (templateId != null && templateId.isNotEmpty)
        'oc_template_id': templateId,
      'profile': profile,
      'apply_now': applyNow,
    });
    return (res.data as Map<String, dynamic>?) ?? const {};
  }

  Future<MachineSummary> updateMachineAutofan(
    String machineId,
    Map<String, dynamic> autofan,
  ) async {
    final res = await dio.put('/api/v1/machines/$machineId/autofan', data: autofan);
    return MachineSummary.fromJson(res.data as Map<String, dynamic>);
  }

  Future<List<WalletModel>> listWallets() async {
    final res = await dio.get('/api/v1/wallets');
    final body = res.data as Map<String, dynamic>;
    final list = (body['wallets'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(WalletModel.fromJson)
        .toList();
  }

  Future<WalletModel> createWallet({
    required String name,
    required String coinSymbol,
    required String address,
    String note = '',
  }) async {
    final res = await dio.post('/api/v1/wallets', data: {
      'name': name.trim(),
      'coin_symbol': coinSymbol.trim().toUpperCase(),
      'address': address.trim(),
      'extra': {
        if (note.trim().isNotEmpty) 'notes': note.trim(),
      },
    });
    return WalletModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<WalletModel> updateWallet(
    String id, {
    required int revision,
    required String name,
    String? coinId,
    required String coinSymbol,
    required String address,
    Map<String, dynamic>? extra,
  }) async {
    final res = await dio.put('/api/v1/wallets/$id', data: {
      'revision': revision,
      'name': name.trim(),
      if (coinId != null && coinId.isNotEmpty) 'coin_id': coinId,
      'coin_symbol': coinSymbol.trim().toUpperCase(),
      'address': address.trim(),
      if (extra != null) 'extra': extra,
    });
    return WalletModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<void> deleteWallet(String id) async {
    await dio.delete('/api/v1/wallets/$id');
  }

  Future<List<AdapterInfoModel>> listAdapters() async {
    final res = await dio.get('/api/v1/adapters');
    final body = res.data as Map<String, dynamic>;
    final list = (body['adapters'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(AdapterInfoModel.fromJson)
        .toList();
  }

  Future<List<PoolPresetModel>> listPools({String? coin}) async {
    final res = await dio.get(
      '/api/v1/pools',
      queryParameters: (coin != null && coin.isNotEmpty) ? {'coin': coin} : null,
    );
    final body = res.data as Map<String, dynamic>;
    final list = (body['pools'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(PoolPresetModel.fromJson)
        .toList();
  }

  Future<List<MachineEventModel>> listMachineMessages(
    String machineId, {
    int limit = 100,
  }) async {
    final res = await dio.get(
      '/api/v1/machines/$machineId/messages',
      queryParameters: {'limit': limit},
    );
    final body = res.data as Map<String, dynamic>;
    final list = (body['messages'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(MachineEventModel.fromJson)
        .toList();
  }

  Future<List<HistorySample>> listMachineHistory(
    String machineId, {
    required String kind,
    int hours = 24,
    int limit = 240,
  }) async {
    final res = await dio.get(
      '/api/v1/machines/$machineId/history',
      queryParameters: {'kind': kind, 'hours': hours, 'limit': limit},
    );
    final body = res.data as Map<String, dynamic>;
    final list = (body['samples'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(HistorySample.fromJson)
        .toList();
  }

  Future<List<FlightSheetModel>> listFlightSheets() async {
    final res = await dio.get('/api/v1/flight-sheets');
    final body = res.data as Map<String, dynamic>;
    final list = (body['flight_sheets'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(FlightSheetModel.fromJson)
        .toList();
  }

  Future<FlightSheetModel> createFlightSheet({
    required String name,
    required List<Map<String, dynamic>> tasks,
  }) async {
    final res = await dio.post('/api/v1/flight-sheets', data: {
      'name': name.trim(),
      'tasks': tasks,
    });
    return FlightSheetModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<FlightSheetModel> updateFlightSheet(
    String id, {
    required int version,
    required String name,
    required List<Map<String, dynamic>> tasks,
  }) async {
    final res = await dio.put('/api/v1/flight-sheets/$id', data: {
      'version': version,
      'name': name.trim(),
      'tasks': tasks,
    });
    return FlightSheetModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<void> deleteFlightSheet(String id) async {
    await dio.delete('/api/v1/flight-sheets/$id');
  }

  Future<List<ScheduleModel>> listSchedules({String? farmId}) async {
    final res = await dio.get(
      '/api/v1/schedules',
      queryParameters: (farmId != null && farmId.isNotEmpty)
          ? {'farm_id': farmId}
          : null,
    );
    final body = res.data as Map<String, dynamic>;
    final list = (body['schedules'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(ScheduleModel.fromJson)
        .toList();
  }

  Future<ScheduleModel> createSchedule({
    String? farmId,
    required String name,
    required bool enabled,
    required String cronExpr,
    required String actionKind,
    required Map<String, dynamic> action,
    required List<String> targetMachineIds,
  }) async {
    final res = await dio.post('/api/v1/schedules', data: {
      if (farmId != null && farmId.isNotEmpty) 'farm_id': farmId,
      'name': name,
      'enabled': enabled,
      'cron_expr': cronExpr,
      'action_kind': actionKind,
      'action': action,
      'target_machine_ids': targetMachineIds,
    });
    return ScheduleModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<ScheduleModel> updateSchedule(
    String id, {
    required String farmId,
    required String name,
    required bool enabled,
    required String cronExpr,
    required String actionKind,
    required Map<String, dynamic> action,
    required List<String> targetMachineIds,
  }) async {
    final res = await dio.put('/api/v1/schedules/$id', data: {
      'farm_id': farmId,
      'name': name,
      'enabled': enabled,
      'cron_expr': cronExpr,
      'action_kind': actionKind,
      'action': action,
      'target_machine_ids': targetMachineIds,
    });
    return ScheduleModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<String> runScheduleNow(String id) async {
    final res = await dio.post('/api/v1/schedules/$id/run');
    final body = res.data as Map<String, dynamic>;
    return (body['job_id'] as String?) ?? '';
  }

  Future<void> deleteSchedule(String id) async {
    await dio.delete('/api/v1/schedules/$id');
  }

  Future<List<JobModel>> listJobs({int limit = 40}) async {
    final res = await dio.get('/api/v1/jobs', queryParameters: {'limit': limit});
    final body = res.data as Map<String, dynamic>;
    final list = (body['jobs'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(JobModel.fromJson)
        .toList();
  }

  Future<JobModel> getJob(String id) async {
    final res = await dio.get('/api/v1/jobs/$id');
    return JobModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<void> cancelJob(String id) async {
    await dio.post('/api/v1/jobs/$id/cancel');
  }

  Future<Map<String, dynamic>> createJob({
    required String kind,
    required Map<String, dynamic> action,
    required List<Map<String, String>> targets,
    required String idempotencyKey,
    bool canary = false,
    int concurrency = 4,
  }) async {
    final res = await dio.post('/api/v1/jobs', data: {
      'kind': kind,
      'action': action,
      'targets': targets,
      'idempotency_key': idempotencyKey,
      'canary': canary,
      'concurrency': concurrency,
    });
    return (res.data as Map<String, dynamic>?) ?? const {};
  }

  Future<List<BMCSensorModel>> getBMCSensors(String machineId) async {
    final res = await dio.get('/api/v1/machines/$machineId/bmc/sensors');
    final body = res.data as Map<String, dynamic>;
    final data = (body['data'] as Map<String, dynamic>?) ?? const {};
    final items = (data['items'] as List<dynamic>?) ?? const [];
    return items
        .whereType<Map<String, dynamic>>()
        .map(BMCSensorModel.fromJson)
        .toList();
  }

  Future<Map<String, dynamic>?> getBIOSSnapshot(String machineId) async {
    final res = await dio.get('/api/v1/machines/$machineId/bios');
    final body = res.data as Map<String, dynamic>;
    return body['snapshot'] as Map<String, dynamic>?;
  }

  Future<AlertRuleModel> getAlertRules() async {
    final res = await dio.get('/api/v1/alerts/rules');
    return AlertRuleModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<AlertRuleModel> updateAlertRules(AlertRuleModel rule) async {
    final res = await dio.put('/api/v1/alerts/rules', data: rule.toJson());
    return AlertRuleModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<List<AlertDeliveryModel>> getAlertDeliveries({
    int limit = 50,
    int offset = 0,
  }) async {
    final res = await dio.get('/api/v1/alerts/deliveries', queryParameters: {
      'limit': limit,
      'offset': offset,
    });
    final body = res.data as Map<String, dynamic>;
    final list = (body['deliveries'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(AlertDeliveryModel.fromJson)
        .toList();
  }

  Future<List<DeviceSessionModel>> listDevices() async {
    final res = await dio.get('/api/v1/auth/devices');
    final body = res.data as Map<String, dynamic>;
    final list = (body['devices'] as List<dynamic>?) ?? const [];
    return list
        .whereType<Map<String, dynamic>>()
        .map(DeviceSessionModel.fromJson)
        .toList();
  }

  Future<void> revokeDevice(String deviceId) async {
    await dio.delete('/api/v1/auth/devices/$deviceId');
  }

  Future<AlertChannelsModel> getAlertChannels() async {
    final res = await dio.get('/api/v1/alerts/channels');
    return AlertChannelsModel.fromJson(res.data as Map<String, dynamic>);
  }

  Future<void> sendTestAlert() async {
    await dio.post('/api/v1/alerts/test');
  }
}
