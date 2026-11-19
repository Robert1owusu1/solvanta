/// Canteen models (EduMetrics parity, Phase 6a).
///
/// A pupil's canteen purse is derived from an append-only ledger: a credit
/// (top-up, refund) adds to the balance, a debit (term fee, purchase) takes
/// from it. `balance` is always computed by the server, never stored, so the
/// app renders what the ledger says and never invents a figure.
library;

int _int(Object? v) => v is num ? v.toInt() : int.tryParse('$v') ?? 0;

String _str(Object? v) => v == null ? '' : '$v';

class CanteenAccount {
  const CanteenAccount({
    required this.id,
    required this.studentId,
    required this.studentName,
    required this.classId,
    required this.className,
    required this.term,
    required this.termFee,
    required this.status,
    required this.balance,
    required this.charged,
    required this.topUps,
    required this.spent,
    required this.transactions,
    required this.lastTransactionAt,
  });

  final String id;
  final String studentId;
  final String studentName;
  final String classId;
  final String className;
  final String term;
  final int termFee;
  final String status;
  final int balance;
  final int charged;
  final int topUps;
  final int spent;
  final int transactions;
  final String lastTransactionAt;

  bool get owes => balance < 0;
  int get owed => balance < 0 ? -balance : 0;

  factory CanteenAccount.fromJson(Map<String, dynamic> j) => CanteenAccount(
        id: _str(j['id']),
        studentId: _str(j['studentId']),
        studentName: _str(j['studentName']),
        classId: _str(j['classId']),
        className: _str(j['className']),
        term: _str(j['term']),
        termFee: _int(j['termFee']),
        status: _str(j['status']),
        balance: _int(j['balance']),
        charged: _int(j['charged']),
        topUps: _int(j['topUps']),
        spent: _int(j['spent']),
        transactions: _int(j['transactions']),
        lastTransactionAt: _str(j['lastTransactionAt']),
      );
}

class CanteenTransaction {
  const CanteenTransaction({
    required this.id,
    required this.accountId,
    required this.studentId,
    required this.term,
    required this.kind,
    required this.direction,
    required this.amount,
    required this.method,
    required this.reference,
    required this.note,
    required this.recordedBy,
    required this.at,
  });

  final String id;
  final String accountId;
  final String studentId;
  final String term;
  final String kind;
  final String direction;
  final int amount;
  final String method;
  final String reference;
  final String note;
  final String recordedBy;
  final String at;

  bool get isCredit => direction == 'credit';
  int get signed => isCredit ? amount : -amount;

  factory CanteenTransaction.fromJson(Map<String, dynamic> j) =>
      CanteenTransaction(
        id: _str(j['id']),
        accountId: _str(j['accountId']),
        studentId: _str(j['studentId']),
        term: _str(j['term']),
        kind: _str(j['kind']),
        direction: _str(j['direction']),
        amount: _int(j['amount']),
        method: _str(j['method']),
        reference: _str(j['reference']),
        note: _str(j['note']),
        recordedBy: _str(j['recordedBy']),
        at: _str(j['at']),
      );
}

class CanteenTermFee {
  const CanteenTermFee({
    required this.id,
    required this.classId,
    required this.term,
    required this.amount,
  });

  final String id;
  final String classId;
  final String term;
  final int amount;

  factory CanteenTermFee.fromJson(Map<String, dynamic> j) => CanteenTermFee(
        id: _str(j['id']),
        classId: _str(j['classId']),
        term: _str(j['term']),
        amount: _int(j['amount']),
      );
}

class CanteenOverview {
  const CanteenOverview({
    required this.term,
    required this.accounts,
    required this.active,
    required this.credits,
    required this.debits,
    required this.balance,
    required this.charged,
    required this.topUps,
    required this.spent,
    required this.transactions,
    required this.owingStudents,
    required this.owing,
    required this.fundedStudents,
    required this.averageBalance,
    required this.studentsWithTopUp,
  });

  final String term;
  final int accounts;
  final int active;
  final int credits;
  final int debits;
  final int balance;
  final int charged;
  final int topUps;
  final int spent;
  final int transactions;
  final int owingStudents;
  final int owing;
  final int fundedStudents;
  final int averageBalance;
  final int studentsWithTopUp;

  factory CanteenOverview.fromJson(Map<String, dynamic> j) => CanteenOverview(
        term: _str(j['term']),
        accounts: _int(j['accounts']),
        active: _int(j['active']),
        credits: _int(j['credits']),
        debits: _int(j['debits']),
        balance: _int(j['balance']),
        charged: _int(j['charged']),
        topUps: _int(j['topUps']),
        spent: _int(j['spent']),
        transactions: _int(j['transactions']),
        owingStudents: _int(j['owingStudents']),
        owing: _int(j['owing']),
        fundedStudents: _int(j['fundedStudents']),
        averageBalance: _int(j['averageBalance']),
        studentsWithTopUp: _int(j['studentsWithTopUp']),
      );
}

class CanteenClassRow {
  const CanteenClassRow({
    required this.classId,
    required this.className,
    required this.accounts,
    required this.credits,
    required this.debits,
    required this.balance,
    required this.owingStudents,
    required this.owing,
    required this.fundedStudents,
  });

  final String classId;
  final String className;
  final int accounts;
  final int credits;
  final int debits;
  final int balance;
  final int owingStudents;
  final int owing;
  final int fundedStudents;

  factory CanteenClassRow.fromJson(Map<String, dynamic> j) => CanteenClassRow(
        classId: _str(j['classId']),
        className: _str(j['className']),
        accounts: _int(j['accounts']),
        credits: _int(j['credits']),
        debits: _int(j['debits']),
        balance: _int(j['balance']),
        owingStudents: _int(j['owingStudents']),
        owing: _int(j['owing']),
        fundedStudents: _int(j['fundedStudents']),
      );
}

class CanteenMethodRow {
  const CanteenMethodRow({
    required this.method,
    required this.count,
    required this.amount,
    required this.share,
  });

  final String method;
  final int count;
  final int amount;
  final int share;

  factory CanteenMethodRow.fromJson(Map<String, dynamic> j) => CanteenMethodRow(
        method: _str(j['method']),
        count: _int(j['count']),
        amount: _int(j['amount']),
        share: _int(j['share']),
      );
}

class CanteenStudentRow {
  const CanteenStudentRow({
    required this.accountId,
    required this.studentId,
    required this.studentName,
    required this.classId,
    required this.className,
    required this.balance,
    required this.owed,
    required this.termFee,
    required this.topUps,
    required this.spent,
    required this.charged,
    required this.lastActivity,
    required this.guardianName,
    required this.guardianPhone,
    required this.guardianPhones,
  });

  final String accountId;
  final String studentId;
  final String studentName;
  final String classId;
  final String className;
  final int balance;
  final int owed;
  final int termFee;
  final int topUps;
  final int spent;
  final int charged;
  final String lastActivity;
  final String guardianName;
  final String guardianPhone;
  final List<String> guardianPhones;

  factory CanteenStudentRow.fromJson(Map<String, dynamic> j) => CanteenStudentRow(
        accountId: _str(j['accountId']),
        studentId: _str(j['studentId']),
        studentName: _str(j['studentName']),
        classId: _str(j['classId']),
        className: _str(j['className']),
        balance: _int(j['balance']),
        owed: _int(j['owed']),
        termFee: _int(j['termFee']),
        topUps: _int(j['topUps']),
        spent: _int(j['spent']),
        charged: _int(j['charged']),
        lastActivity: _str(j['lastActivity']),
        guardianName: _str(j['guardianName']),
        guardianPhone: _str(j['guardianPhone']),
        guardianPhones: [
          for (final p in (j['guardianPhones'] as List? ?? const [])) '$p',
        ],
      );
}

class CanteenTrendPoint {
  const CanteenTrendPoint({
    required this.period,
    required this.credits,
    required this.debits,
    required this.net,
    required this.count,
  });

  final String period;
  final int credits;
  final int debits;
  final int net;
  final int count;

  factory CanteenTrendPoint.fromJson(Map<String, dynamic> j) => CanteenTrendPoint(
        period: _str(j['period']),
        credits: _int(j['credits']),
        debits: _int(j['debits']),
        net: _int(j['net']),
        count: _int(j['count']),
      );
}

class CanteenStudentReport {
  const CanteenStudentReport({
    required this.account,
    required this.transactions,
  });

  final CanteenAccount account;
  final List<CanteenTransaction> transactions;

  factory CanteenStudentReport.fromJson(Map<String, dynamic> j) =>
      CanteenStudentReport(
        account: CanteenAccount.fromJson(
            (j['account'] as Map).cast<String, dynamic>()),
        transactions: [
          for (final t in (j['transactions'] as List? ?? const []))
            CanteenTransaction.fromJson((t as Map).cast<String, dynamic>()),
        ],
      );
}
