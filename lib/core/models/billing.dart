// Billing, plans and subscriptions (Phase 4) — mirrors
// `backend/internal/domain/billing.go`. Money is in integer pesewas.

class PlatformSettings {
  final String billingMode; // 'testing' | 'live'
  final String liveStartDate; // yyyy-MM-dd, or ''
  final int graceDays;
  final bool enforcementEnabled;
  final String currency;
  final String defaultBillingCycle;
  final int aiCreditPricePesewas;
  final int expertReviewCreditPricePesewas;
  final int expertReviewSlaHours;
  final int lowCreditThreshold;
  final int renewalReminderDays;
  final String dunningDays;
  final String prorationMode;
  final bool schoolTopupEnabled;
  final String salesPhone;
  final String salesWhatsapp;
  final String salesEmail;
  final String paystackCallbackUrl;

  const PlatformSettings({
    this.billingMode = 'testing',
    this.liveStartDate = '',
    this.graceDays = 7,
    this.enforcementEnabled = false,
    this.currency = 'GHS',
    this.defaultBillingCycle = 'month',
    this.aiCreditPricePesewas = 0,
    this.expertReviewCreditPricePesewas = 0,
    this.expertReviewSlaHours = 72,
    this.lowCreditThreshold = 5,
    this.renewalReminderDays = 7,
    this.dunningDays = '1,3,5',
    this.prorationMode = 'next_cycle',
    this.schoolTopupEnabled = true,
    this.salesPhone = '',
    this.salesWhatsapp = '',
    this.salesEmail = '',
    this.paystackCallbackUrl = '',
  });

  bool get isLive => billingMode == 'live';

  factory PlatformSettings.fromJson(Map<String, dynamic> j) => PlatformSettings(
        billingMode: (j['billingMode'] ?? 'testing') as String,
        liveStartDate: (j['liveStartDate'] ?? '') as String,
        graceDays: ((j['graceDays'] ?? 7) as num).toInt(),
        enforcementEnabled: (j['enforcementEnabled'] ?? false) as bool,
        currency: (j['currency'] ?? 'GHS') as String,
        defaultBillingCycle: (j['defaultBillingCycle'] ?? 'month') as String,
        aiCreditPricePesewas: ((j['aiCreditPricePesewas'] ?? 0) as num).toInt(),
        expertReviewCreditPricePesewas:
            ((j['expertReviewCreditPricePesewas'] ?? 0) as num).toInt(),
        expertReviewSlaHours: ((j['expertReviewSlaHours'] ?? 72) as num).toInt(),
        lowCreditThreshold: ((j['lowCreditThreshold'] ?? 5) as num).toInt(),
        renewalReminderDays: ((j['renewalReminderDays'] ?? 7) as num).toInt(),
        dunningDays: (j['dunningDays'] ?? '1,3,5') as String,
        prorationMode: (j['prorationMode'] ?? 'next_cycle') as String,
        schoolTopupEnabled: (j['schoolTopupEnabled'] ?? true) as bool,
        salesPhone: (j['salesPhone'] ?? '') as String,
        salesWhatsapp: (j['salesWhatsapp'] ?? '') as String,
        salesEmail: (j['salesEmail'] ?? '') as String,
        paystackCallbackUrl: (j['paystackCallbackUrl'] ?? '') as String,
      );

  /// Always the full document: PUT /api/platform/billing replaces the row,
  /// so omitting a field would reset it.
  Map<String, dynamic> toJson() => {
        'billingMode': billingMode,
        'liveStartDate': liveStartDate,
        'graceDays': graceDays,
        'enforcementEnabled': enforcementEnabled,
        'currency': currency,
        'defaultBillingCycle': defaultBillingCycle,
        'aiCreditPricePesewas': aiCreditPricePesewas,
        'expertReviewCreditPricePesewas': expertReviewCreditPricePesewas,
        'expertReviewSlaHours': expertReviewSlaHours,
        'lowCreditThreshold': lowCreditThreshold,
        'renewalReminderDays': renewalReminderDays,
        'dunningDays': dunningDays,
        'prorationMode': prorationMode,
        'schoolTopupEnabled': schoolTopupEnabled,
        'salesPhone': salesPhone,
        'salesWhatsapp': salesWhatsapp,
        'salesEmail': salesEmail,
        'paystackCallbackUrl': paystackCallbackUrl,
      };

  PlatformSettings copyWith({
    String? billingMode,
    String? liveStartDate,
    int? graceDays,
    bool? enforcementEnabled,
    int? aiCreditPricePesewas,
    int? expertReviewCreditPricePesewas,
    int? expertReviewSlaHours,
    int? lowCreditThreshold,
    String? dunningDays,
    bool? schoolTopupEnabled,
    String? salesPhone,
    String? salesWhatsapp,
    String? salesEmail,
  }) =>
      PlatformSettings(
        billingMode: billingMode ?? this.billingMode,
        liveStartDate: liveStartDate ?? this.liveStartDate,
        graceDays: graceDays ?? this.graceDays,
        enforcementEnabled: enforcementEnabled ?? this.enforcementEnabled,
        currency: currency,
        defaultBillingCycle: defaultBillingCycle,
        aiCreditPricePesewas: aiCreditPricePesewas ?? this.aiCreditPricePesewas,
        expertReviewCreditPricePesewas:
            expertReviewCreditPricePesewas ?? this.expertReviewCreditPricePesewas,
        expertReviewSlaHours: expertReviewSlaHours ?? this.expertReviewSlaHours,
        lowCreditThreshold: lowCreditThreshold ?? this.lowCreditThreshold,
        renewalReminderDays: renewalReminderDays,
        dunningDays: dunningDays ?? this.dunningDays,
        prorationMode: prorationMode,
        schoolTopupEnabled: schoolTopupEnabled ?? this.schoolTopupEnabled,
        salesPhone: salesPhone ?? this.salesPhone,
        salesWhatsapp: salesWhatsapp ?? this.salesWhatsapp,
        salesEmail: salesEmail ?? this.salesEmail,
        paystackCallbackUrl: paystackCallbackUrl,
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
  final String description;
  final int sortOrder;
  final int aiCreditsIncluded;
  final int expertReviewCreditsIncluded;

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
    this.description = '',
    this.sortOrder = 0,
    this.aiCreditsIncluded = 0,
    this.expertReviewCreditsIncluded = 0,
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
        description: (j['description'] ?? '') as String,
        sortOrder: ((j['sortOrder'] ?? 0) as num).toInt(),
        aiCreditsIncluded: ((j['aiCreditsIncluded'] ?? 0) as num).toInt(),
        expertReviewCreditsIncluded:
            ((j['expertReviewCreditsIncluded'] ?? 0) as num).toInt(),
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
        'description': description,
        'sortOrder': sortOrder,
        'aiCreditsIncluded': aiCreditsIncluded,
        'expertReviewCreditsIncluded': expertReviewCreditsIncluded,
      };

  Plan copyWith({
    String? name,
    bool? isFreeTier,
    int? pricePerStudentMonth,
    int? pricePerStudentTerm,
    bool? active,
    Map<String, bool>? features,
    Map<String, int?>? limits,
    int? aiCreditsIncluded,
    int? expertReviewCreditsIncluded,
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
        description: description,
        sortOrder: sortOrder,
        aiCreditsIncluded: aiCreditsIncluded ?? this.aiCreditsIncluded,
        expertReviewCreditsIncluded:
            expertReviewCreditsIncluded ?? this.expertReviewCreditsIncluded,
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
  final bool enforcementEnabled;
  final bool canBuyCredits;
  final bool paystackConfigured;
  final WalletSummary wallet;
  final List<TopupPack> topupPacks;
  final SalesContact sales;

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
    this.enforcementEnabled = false,
    this.canBuyCredits = false,
    this.paystackConfigured = false,
    this.wallet = const WalletSummary(),
    this.topupPacks = const [],
    this.sales = const SalesContact(),
  });

  /// Charges and credit deductions apply only when both live mode and the
  /// master enforcement switch are on.
  bool get enforced => liveOn && enforcementEnabled;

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

  /// Never lets a missing or oddly-typed object key crash parsing.
  static Map<String, dynamic> _obj(Object? v) => v is Map
      ? Map<String, dynamic>.from(v)
      : const <String, dynamic>{};

  factory MyBilling.fromJson(Map<String, dynamic> j) {
    final usage = _obj(j['usage']);
    final preview = _obj(j['preview']);
    final sub = _obj(j['subscription']);
    final plans = (j['availablePlans'] ?? const []) as List;
    return MyBilling(
      billingMode: (j['billingMode'] ?? 'testing') as String,
      liveOn: (j['liveOn'] ?? false) as bool,
      liveStartDate: (j['liveStartDate'] ?? '') as String,
      graceDays: ((j['graceDays'] ?? 7) as num).toInt(),
      schoolKind: (j['schoolKind'] ?? 'school') as String,
      canManagePlan: (j['canManagePlan'] ?? false) as bool,
      paymentProvider: (j['paymentProvider'] ?? 'mock') as String,
      plan: Plan.fromJson(_obj(j['plan'])),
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
      enforcementEnabled: (j['enforcementEnabled'] ?? false) as bool,
      canBuyCredits: (j['canBuyCredits'] ?? false) as bool,
      paystackConfigured: (j['paystackConfigured'] ?? false) as bool,
      wallet: j['wallet'] is Map
          ? WalletSummary.fromJson(Map<String, dynamic>.from(j['wallet'] as Map))
          : const WalletSummary(),
      topupPacks: ((j['topupPacks'] ?? const []) as List)
          .whereType<Map>()
          .map((p) => TopupPack.fromJson(Map<String, dynamic>.from(p)))
          .toList(),
      sales: j['sales'] is Map
          ? SalesContact.fromJson(Map<String, dynamic>.from(j['sales'] as Map))
          : const SalesContact(),
    );
  }
}

/// Formats pesewas as `GHS 90.00`.
String formatGhs(int pesewas) => 'GHS ${(pesewas / 100).toStringAsFixed(2)}';

/// Fallback sales address when the super admin has not set one. School plans
/// are always arranged with sales; only credit top-ups are self-service.
const String salesContact = 'sales@solvanta.app';

// --- Paystack billing -------------------------------------------------------

const String aiMarkingCredit = 'ai_marking_credit';
const String expertReviewCredit = 'expert_review_credit';

String creditTypeLabel(String type) => switch (type) {
      aiMarkingCredit => 'AI marking credits',
      expertReviewCredit => 'Expert review credits',
      _ => type,
    };

int _int(Object? v) => ((v ?? 0) as num).toInt();
String _str(Object? v) => (v ?? '') as String;

class SalesContact {
  final String phone;
  final String whatsapp;
  final String email;
  const SalesContact({this.phone = '', this.whatsapp = '', this.email = salesContact});
  factory SalesContact.fromJson(Map<String, dynamic> j) => SalesContact(
        phone: _str(j['phone']),
        whatsapp: _str(j['whatsapp']),
        email: _str(j['email']).isEmpty ? salesContact : _str(j['email']),
      );
}

class Wallet {
  final String creditType;
  final int available;
  final int reserved;
  const Wallet({required this.creditType, this.available = 0, this.reserved = 0});
  factory Wallet.fromJson(Map<String, dynamic> j) => Wallet(
        creditType: _str(j['creditType']),
        available: _int(j['available']),
        reserved: _int(j['reserved']),
      );
}

class WalletSummary {
  final List<Wallet> wallets;
  final bool low;
  const WalletSummary({this.wallets = const [], this.low = false});

  Wallet of(String type) => wallets.firstWhere((w) => w.creditType == type,
      orElse: () => Wallet(creditType: type));

  factory WalletSummary.fromJson(Map<String, dynamic> j) => WalletSummary(
        wallets: ((j['wallets'] ?? const []) as List)
            .whereType<Map>()
            .map((w) => Wallet.fromJson(Map<String, dynamic>.from(w)))
            .toList(),
        low: (j['low'] ?? false) as bool,
      );
}

class TopupPack {
  final String id;
  final String name;
  final String description;
  final String creditType;
  final int credits;
  final int pricePesewas;
  final String currency;
  final String audience; // independent | school | both
  final bool active;
  final int sortOrder;

  const TopupPack({
    required this.id,
    required this.name,
    this.description = '',
    required this.creditType,
    required this.credits,
    required this.pricePesewas,
    this.currency = 'GHS',
    this.audience = 'both',
    this.active = true,
    this.sortOrder = 0,
  });

  factory TopupPack.fromJson(Map<String, dynamic> j) => TopupPack(
        id: _str(j['id']),
        name: _str(j['name']),
        description: _str(j['description']),
        creditType: _str(j['creditType']),
        credits: _int(j['credits']),
        pricePesewas: _int(j['pricePesewas']),
        currency: j['currency'] == null ? 'GHS' : _str(j['currency']),
        audience: j['audience'] == null ? 'both' : _str(j['audience']),
        active: (j['active'] ?? true) as bool,
        sortOrder: _int(j['sortOrder']),
      );

  Map<String, dynamic> toJson() => {
        if (id.isNotEmpty) 'id': id,
        'name': name,
        'description': description,
        'creditType': creditType,
        'credits': credits,
        'pricePesewas': pricePesewas,
        'currency': currency,
        'audience': audience,
        'active': active,
        'sortOrder': sortOrder,
      };
}

/// The server's answer to a checkout: either an already-active purchase
/// (free plan, testing mode) or a Paystack page to open.
class CheckoutResult {
  final String reference;
  final String authorizationUrl;
  final int amountPesewas;
  final String currency;
  final bool activated;
  final String purpose;
  final int credits;

  const CheckoutResult({
    required this.reference,
    this.authorizationUrl = '',
    this.amountPesewas = 0,
    this.currency = 'GHS',
    this.activated = false,
    this.purpose = '',
    this.credits = 0,
  });

  bool get needsPayment => !activated && authorizationUrl.isNotEmpty;

  factory CheckoutResult.fromJson(Map<String, dynamic> j) => CheckoutResult(
        reference: _str(j['reference']),
        authorizationUrl: _str(j['authorizationUrl']),
        amountPesewas: _int(j['amountPesewas']),
        currency: j['currency'] == null ? 'GHS' : _str(j['currency']),
        activated: (j['activated'] ?? false) as bool,
        purpose: _str(j['purpose']),
        credits: _int(j['credits']),
      );
}

/// GET /api/billing/verify/:reference.
class PaymentStatus {
  final String reference;
  final String status; // pending | processing | succeeded | failed | expired
  final WalletSummary wallet;
  const PaymentStatus({required this.reference, required this.status, this.wallet = const WalletSummary()});

  bool get succeeded => status == 'succeeded';
  bool get failed => status == 'failed' || status == 'expired' || status == 'abandoned';

  factory PaymentStatus.fromJson(Map<String, dynamic> j) {
    final intent = (j['intent'] ?? const {}) as Map;
    return PaymentStatus(
      reference: _str(intent['reference']),
      status: _str(intent['status']),
      wallet: j['wallet'] is Map
          ? WalletSummary.fromJson(Map<String, dynamic>.from(j['wallet'] as Map))
          : const WalletSummary(),
    );
  }
}

class PaymentRecord {
  final String reference;
  final String purpose;
  final int amountPesewas;
  final String currency;
  final String status;
  final String channel;
  final String paidAt;
  final String last4;
  final String cardBrand;

  const PaymentRecord({
    required this.reference,
    this.purpose = '',
    this.amountPesewas = 0,
    this.currency = 'GHS',
    this.status = '',
    this.channel = '',
    this.paidAt = '',
    this.last4 = '',
    this.cardBrand = '',
  });

  factory PaymentRecord.fromJson(Map<String, dynamic> j) => PaymentRecord(
        reference: _str(j['reference']),
        purpose: _str(j['purpose']),
        amountPesewas: _int(j['amountPesewas']),
        currency: j['currency'] == null ? 'GHS' : _str(j['currency']),
        status: _str(j['status']),
        channel: _str(j['channel']),
        paidAt: _str(j['paidAt']),
        last4: _str(j['last4']),
        cardBrand: _str(j['cardBrand']),
      );
}

class LedgerEntry {
  final String creditType;
  final String entryType;
  final int deltaAvailable;
  final int deltaReserved;
  final int balanceAvailableAfter;
  final String reason;
  final String createdAt;

  const LedgerEntry({
    required this.creditType,
    required this.entryType,
    this.deltaAvailable = 0,
    this.deltaReserved = 0,
    this.balanceAvailableAfter = 0,
    this.reason = '',
    this.createdAt = '',
  });

  factory LedgerEntry.fromJson(Map<String, dynamic> j) => LedgerEntry(
        creditType: _str(j['creditType']),
        entryType: _str(j['entryType']),
        deltaAvailable: _int(j['deltaAvailable']),
        deltaReserved: _int(j['deltaReserved']),
        balanceAvailableAfter: _int(j['balanceAvailableAfter']),
        reason: _str(j['reason']),
        createdAt: _str(j['createdAt']),
      );
}

class ReviewMark {
  final int questionNumber;
  final double marks;
  final double maxMarks;
  final String comment;
  const ReviewMark({required this.questionNumber, this.marks = 0, this.maxMarks = 0, this.comment = ''});

  factory ReviewMark.fromJson(Map<String, dynamic> j) => ReviewMark(
        questionNumber: _int(j['questionNumber']),
        marks: ((j['marks'] ?? 0) as num).toDouble(),
        maxMarks: ((j['maxMarks'] ?? 0) as num).toDouble(),
        comment: _str(j['comment']),
      );

  Map<String, dynamic> toJson() => {
        'questionNumber': questionNumber,
        'marks': marks,
        'maxMarks': maxMarks,
        if (comment.isNotEmpty) 'comment': comment,
      };
}

class ExpertReview {
  final String id;
  final String tenantId;
  final String requestedBy;
  final String studentId;
  final String assessmentId;
  final String draftId;
  final String status;
  final String expertUserId;
  final String dueAt;
  final String notes;
  final List<ReviewMark> marks;
  final double proposedTotal;
  final double maxTotal;
  final String createdAt;

  const ExpertReview({
    required this.id,
    this.tenantId = '',
    this.requestedBy = '',
    this.studentId = '',
    this.assessmentId = '',
    this.draftId = '',
    required this.status,
    this.expertUserId = '',
    this.dueAt = '',
    this.notes = '',
    this.marks = const [],
    this.proposedTotal = 0,
    this.maxTotal = 0,
    this.createdAt = '',
  });

  bool get awaitingTeacher => status == 'submitted';
  bool get open => const {'requested', 'assigned', 'in_review', 'submitted'}.contains(status);

  String get statusLabel => switch (status) {
        'requested' => 'Waiting for an expert',
        'assigned' => 'Expert assigned',
        'in_review' => 'In review',
        'submitted' => 'Ready for you',
        'accepted' => 'Accepted',
        'rejected' => 'Rejected — credit returned',
        'cancelled' => 'Cancelled — credit returned',
        'expired' => 'Expired — credit returned',
        _ => status,
      };

  factory ExpertReview.fromJson(Map<String, dynamic> j) => ExpertReview(
        id: _str(j['id']),
        tenantId: _str(j['tenantId']),
        requestedBy: _str(j['requestedBy']),
        studentId: _str(j['studentId']),
        assessmentId: _str(j['assessmentId']),
        draftId: _str(j['draftId']),
        status: _str(j['status']),
        expertUserId: _str(j['expertUserId']),
        dueAt: _str(j['dueAt']),
        notes: _str(j['notes']),
        marks: ((j['marks'] ?? const []) as List)
            .whereType<Map>()
            .map((m) => ReviewMark.fromJson(Map<String, dynamic>.from(m)))
            .toList(),
        proposedTotal: ((j['proposedTotal'] ?? 0) as num).toDouble(),
        maxTotal: ((j['maxTotal'] ?? 0) as num).toDouble(),
        createdAt: _str(j['createdAt']),
      );
}


/// Parses a GHS amount typed by an admin ("12", "12.5", "12.50") into exact
/// integer pesewas without going through a float. Returns null when invalid.
int? parseGhsToPesewas(String input) {
  final m = RegExp(r'^\s*(\d{1,9})(?:\.(\d{1,2}))?\s*$').firstMatch(input);
  if (m == null) return null;
  final cedis = int.parse(m.group(1)!);
  final frac = (m.group(2) ?? '').padRight(2, '0');
  return cedis * 100 + int.parse(frac.isEmpty ? '0' : frac);
}

/// Formats pesewas for an input field ("12.50"), the inverse of
/// [parseGhsToPesewas].
String pesewasToInput(int pesewas) =>
    '${pesewas ~/ 100}.${(pesewas % 100).toString().padLeft(2, '0')}';
