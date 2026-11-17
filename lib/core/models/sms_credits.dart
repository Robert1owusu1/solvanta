/// The platform's SMS credit ledger (parity Phase 5).
///
/// A credit is spent per text the provider actually accepted. Entries are
/// append-only: a purchase adds, a send subtracts one, and the balance is the
/// sum of the deltas — so the activity list and the balance can never
/// disagree. A debit's [SmsCreditEntry.ref] is the SMS log id it paid for,
/// which proves each send was metered once.
library;

class SmsCreditEntry {
  const SmsCreditEntry({
    required this.id,
    required this.delta,
    required this.reason,
    this.actor = '',
    this.ref = '',
    required this.at,
  });

  final String id;

  /// Positive for a purchase or grant, negative for a send.
  final int delta;

  /// `purchase`, `grant`, `adjustment` or `send`.
  final String reason;

  /// Who made the manual movement (empty for automated sends).
  final String actor;

  /// The SMS log row a send paid for, or the note on a manual movement.
  final String ref;

  final String at;

  bool get isSend => reason == 'send';

  String get label => switch (reason) {
        'purchase' => 'Purchase',
        'grant' => 'Grant',
        'adjustment' => 'Adjustment',
        'send' => 'Text sent',
        _ => reason,
      };

  factory SmsCreditEntry.fromJson(Map<String, dynamic> json) => SmsCreditEntry(
        id: (json['id'] ?? '') as String,
        delta: (json['delta'] ?? 0) as int,
        reason: (json['reason'] ?? '') as String,
        actor: (json['actor'] ?? '') as String,
        ref: (json['ref'] ?? '') as String,
        at: (json['at'] ?? '') as String,
      );
}

/// One ledger row with the balance it produced. The running balance is
/// computed from the deltas in order; it is never stored as a fact of its own.
class SmsActivity {
  const SmsActivity({required this.entry, required this.balanceAfter});

  final SmsCreditEntry entry;
  final int balanceAfter;

  factory SmsActivity.fromJson(Map<String, dynamic> json) => SmsActivity(
        entry: SmsCreditEntry.fromJson(json),
        balanceAfter: (json['balanceAfter'] ?? 0) as int,
      );
}

class SmsCreditAccount {
  const SmsCreditAccount({
    required this.balance,
    required this.purchased,
    required this.spent,
    required this.sentThisMonth,
    this.activity = const [],
  });

  final int balance;
  final int purchased;
  final int spent;
  final int sentThisMonth;

  /// Newest first, as the server returns it.
  final List<SmsActivity> activity;

  factory SmsCreditAccount.fromJson(Map<String, dynamic> json) =>
      SmsCreditAccount(
        balance: (json['balance'] ?? 0) as int,
        purchased: (json['purchased'] ?? 0) as int,
        spent: (json['spent'] ?? 0) as int,
        sentThisMonth: (json['sentThisMonth'] ?? 0) as int,
        activity: [
          for (final a in (json['activity'] ?? const []) as List)
            if (a is Map) SmsActivity.fromJson(a.cast<String, dynamic>()),
        ],
      );
}
