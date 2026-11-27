// Billing, plans and subscriptions (Phase 4) — mirrors
// `backend/internal/domain/billing.go`. Money is in integer pesewas.

class PlatformSettings {
  final String billingMode; // 'testing' | 'live'
  final String liveStartDate; // yyyy-MM-dd, or ''
  final int graceDays;

  const PlatformSettings({
    this.billingMode = 'testing',
    this.liveStartDate = '',
    this.graceDays = 7,
  });

  bool get isLive => billingMode == 'live';

  factory PlatformSettings.fromJson(Map<String, dynamic> j) => PlatformSettings(
        billingMode: (j['billingMode'] ?? 'testing') as String,
        liveStartDate: (j['liveStartDate'] ?? '') as String,
        graceDays: ((j['graceDays'] ?? 7) as num).toInt(),
      );

  Map<String, dynamic> toJson() => {
        'billingMode': billingMode,
        if (liveStartDate.isNotEmpty) 'liveStartDate': liveStartDate,
        'graceDays': graceDays,
      };

  PlatformSettings copyWith(
          {String? billingMode, String? liveStartDate, int? graceDays}) =>
      PlatformSettings(
        billingMode: billingMode ?? this.billingMode,
        liveStartDate: liveStartDate ?? this.liveStartDate,
        graceDays: graceDays ?? this.graceDays,
      );
}

class Plan {
  final String id;
  final String name;
  final String kind; // 'independent' | 'school'
  final bool isFreeTier;
  final int pricePerStudentMonth; // pesewas
  final int pricePerStudentTerm; // pesewas
  final String currency;
  final bool active;
  final Map<String, bool> features;
  final Map<String, int?> limits; // null = unlimited

  const Plan({
    required this.id,
    required this.name,
    this.kind = 'independent',
    this.isFreeTier = false,
    this.pricePerStudentMonth = 0,
    this.pricePerStudentTerm = 0,
    this.currency = 'GHS',
    this.active = true,
    this.features = const {},
    this.limits = const {},
  });

  bool includes(String feature) => features[feature] ?? false;

  /// Whether this plan is the free, self-serve tier (price ignored).
  bool get isPaid =>
      !isFreeTier &&
      (pricePerStudentMonth > 0 || pricePerStudentTerm > 0);

  /// A plan limit's display value; `Unlimited` when NULL/absent.
  String limitLabel(String key) {
    if (!limits.containsKey(key) || limits[key] == null) return 'Unlimited';
    return '${limits[key]}';
  }

  /// The feature keys this plan includes, for a compact summary.
  List<String> get includedFeatures =>
      features.entries.where((e) => e.value).map((e) => e.key).toList();

  factory Plan.fromJson(Map<String, dynamic> j) => Plan(
        id: (j['id'] ?? '') as String,
        name: (j['name'] ?? '') as String,
        kind: (j['kind'] ?? 'independent') as String,
        isFreeTier: (j['isFreeTier'] ?? false) as bool,
        pricePerStudentMonth: ((j['pricePerStudentMonth'] ?? 0) as num).toInt(),
        pricePerStudentTerm: ((j['pricePerStudentTerm'] ?? 0) as num).toInt(),
        currency: (j['currency'] ?? 'GHS') as String,
        active: (j['active'] ?? true) as bool,
        features: ((j['features'] ?? const {}) as Map)
            .map((k, v) => MapEntry(k as String, v as bool)),
        limits: ((j['limits'] ?? const {}) as Map)
            .map((k, v) => MapEntry(k as String, (v as num?)?.toInt())),
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'kind': kind,
        'isFreeTier': isFreeTier,
        'pricePerStudentMonth': pricePerStudentMonth,
        'pricePerStudentTerm': pricePerStudentTerm,
        'currency': currency,
        'active': active,
        'features': features,
        'limits': limits,
      };

  Plan copyWith({
    String? name,
    bool? isFreeTier,
    int? pricePerStudentMonth,
    int? pricePerStudentTerm,
    bool? active,
    Map<String, bool>? features,
    Map<String, int?>? limits,
  }) =>
      Plan(
        id: id,
        name: name ?? this.name,
        kind: kind,
        isFreeTier: isFreeTier ?? this.isFreeTier,
        pricePerStudentMonth: pricePerStudentMonth ?? this.pricePerStudentMonth,
        pricePerStudentTerm: pricePerStudentTerm ?? this.pricePerStudentTerm,
        currency: currency,
        active: active ?? this.active,
        features: features ?? this.features,
        limits: limits ?? this.limits,
      );
}

/// A tenant's billing status, as served by `GET /api/billing/me`.
class MyBilling {
  final String billingMode;
  final bool liveOn;
  final String liveStartDate;
  final int graceDays;
  final String schoolKind;
  final bool canManagePlan;
  final String paymentProvider;
  final Plan plan;
  final String subscriptionPlanId;
  final String subscriptionStatus;
  final String billingCycle;
  final String periodEnd;
  final int peakStudents;
  final int classes;
  final int teachers;
  final int aiPages;
  final int exports;
  final int previewMonthPesewas;
  final int previewTermPesewas;
  final List<Plan> availablePlans;

  const MyBilling({
    required this.billingMode,
    required this.liveOn,
    required this.liveStartDate,
    this.graceDays = 7,
    this.schoolKind = 'school',
    this.canManagePlan = false,
    this.paymentProvider = 'mock',
    required this.plan,
    this.subscriptionPlanId = '',
    this.subscriptionStatus = '',
    this.billingCycle = 'month',
    this.periodEnd = '',
    required this.peakStudents,
    this.classes = 0,
    this.teachers = 0,
    this.aiPages = 0,
    this.exports = 0,
    required this.previewMonthPesewas,
    required this.previewTermPesewas,
    this.availablePlans = const [],
  });

  bool get isTesting => billingMode == 'testing';

  /// The workspace may choose a plan itself (the independent owner).
  bool get isIndependent => schoolKind == 'independent';

  /// A human label for the subscription state.
  String get statusLabel => switch (subscriptionStatus) {
        'testing' => 'Testing — free access',
        'free' => 'Free plan',
        'active' => 'Active',
        'past_due' => 'Payment due',
        'cancelled' => 'Cancelled',
        _ => subscriptionStatus.isEmpty ? 'Active' : subscriptionStatus,
      };

  factory MyBilling.fromJson(Map<String, dynamic> j) {
    final usage = (j['usage'] ?? const {}) as Map<String, dynamic>;
    final preview = (j['preview'] ?? const {}) as Map<String, dynamic>;
    final sub = (j['subscription'] ?? const {}) as Map<String, dynamic>;
    final plans = (j['availablePlans'] ?? const []) as List;
    return MyBilling(
      billingMode: (j['billingMode'] ?? 'testing') as String,
      liveOn: (j['liveOn'] ?? false) as bool,
      liveStartDate: (j['liveStartDate'] ?? '') as String,
      graceDays: ((j['graceDays'] ?? 7) as num).toInt(),
      schoolKind: (j['schoolKind'] ?? 'school') as String,
      canManagePlan: (j['canManagePlan'] ?? false) as bool,
      paymentProvider: (j['paymentProvider'] ?? 'mock') as String,
      plan: Plan.fromJson((j['plan'] ?? const {}) as Map<String, dynamic>),
      subscriptionPlanId: (sub['planId'] ?? '') as String,
      subscriptionStatus: (sub['status'] ?? '') as String,
      billingCycle: (sub['billingCycle'] ?? 'month') as String,
      periodEnd: (sub['periodEnd'] ?? '') as String,
      peakStudents: ((usage['peakStudents'] ?? 0) as num).toInt(),
      classes: ((usage['classes'] ?? 0) as num).toInt(),
      teachers: ((j['teachers'] ?? usage['teachers'] ?? 0) as num).toInt(),
      aiPages: ((usage['aiPages'] ?? 0) as num).toInt(),
      exports: ((usage['exports'] ?? 0) as num).toInt(),
      previewMonthPesewas: ((preview['month'] ?? 0) as num).toInt(),
      previewTermPesewas: ((preview['term'] ?? 0) as num).toInt(),
      availablePlans: plans
          .whereType<Map>()
          .map((p) => Plan.fromJson(Map<String, dynamic>.from(p)))
          .toList(),
    );
  }
}

/// Formats pesewas as `GHS 90.00`.
String formatGhs(int pesewas) => 'GHS ${(pesewas / 100).toStringAsFixed(2)}';

/// SOLVANTA never takes money in-app. Paid plans (anything but the free tier)
/// are arranged with sales; this is where schools are pointed to do that.
const String salesContact = 'sales@solvanta.app';

