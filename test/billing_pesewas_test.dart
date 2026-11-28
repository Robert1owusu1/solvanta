import 'package:flutter_test/flutter_test.dart';
import 'package:solvanta/core/models/billing.dart';
import 'package:solvanta/core/models/role.dart';

MyBilling _billing(Map<String, dynamic> extra) => MyBilling.fromJson({
      'billingMode': 'live',
      'liveOn': false,
      'liveStartDate': '',
      'plan': {'id': 'free', 'name': 'Free', 'kind': 'independent'},
      'peakStudents': 0,
      ...extra,
    });

void main() {
  group('parseGhsToPesewas', () {
    test('parses whole and fractional cedis exactly', () {
      expect(parseGhsToPesewas('12'), 1200);
      expect(parseGhsToPesewas('12.5'), 1250);
      expect(parseGhsToPesewas('12.50'), 1250);
      expect(parseGhsToPesewas('0.01'), 1);
      expect(parseGhsToPesewas('  7.07  '), 707);
    });

    test('rejects malformed amounts', () {
      for (final bad in ['', '12.', '.', '12.345', '-5', '1e3', '1,500.00', 'abc']) {
        expect(parseGhsToPesewas(bad), isNull, reason: bad);
      }
    });
  });

  group('pesewasToInput', () {
    test('is the exact inverse of the parser', () {
      for (final p in [0, 1, 99, 100, 105, 1250, 999999]) {
        expect(parseGhsToPesewas(pesewasToInput(p)), p);
      }
      expect(pesewasToInput(1250), '12.50');
      expect(pesewasToInput(5), '0.05');
    });
  });

  group('MyBilling', () {
    test('parses enforcement, wallet, packs and sales from a payload', () {
      final b = _billing({
        'enforcementEnabled': true,
        'canBuyCredits': true,
        'paystackConfigured': true,
        'wallet': {
          'low': true,
          'wallets': [
            {'creditType': aiMarkingCredit, 'available': 3, 'reserved': 1},
            {'creditType': expertReviewCredit, 'available': 0},
          ],
        },
        'topupPacks': [
          {
            'id': 'p1',
            'name': 'AI 50',
            'creditType': aiMarkingCredit,
            'credits': 50,
            'pricePesewas': 5000,
          },
        ],
        'sales': {'phone': '0240000000', 'whatsapp': '233240000000'},
      });
      expect(b.canBuyCredits, isTrue);
      expect(b.wallet.low, isTrue);
      expect(b.wallet.of(aiMarkingCredit).available, 3);
      expect(b.wallet.of(aiMarkingCredit).reserved, 1);
      expect(b.wallet.of(expertReviewCredit).available, 0);
      expect(b.topupPacks.single.credits, 50);
      expect(b.topupPacks.single.pricePesewas, 5000);
      expect(b.sales.phone, '0240000000');
      expect(b.sales.email, salesContact); // fallback address
    });

    test('is enforced only when live AND the switch is on', () {
      expect(_billing({}).enforced, isFalse);
      expect(_billing({'billingMode': 'live', 'liveOn': true}).enforced, isFalse);
      expect(
          _billing({
            'billingMode': 'live',
            'liveOn': true,
            'enforcementEnabled': true,
          }).enforced,
          isTrue);
    });
  });

  group('PlatformSettings', () {
    test('round-trips through toJson (PUT replaces the whole row)', () {
      const s = PlatformSettings(
        billingMode: 'live',
        liveStartDate: '2026-12-01',
        enforcementEnabled: true,
        aiCreditPricePesewas: 250,
        salesPhone: '0240000000',
      );
      final back = PlatformSettings.fromJson(s.toJson());
      expect(back.billingMode, 'live');
      expect(back.isLive, isTrue);
      expect(back.liveStartDate, '2026-12-01');
      expect(back.enforcementEnabled, isTrue);
      expect(back.aiCreditPricePesewas, 250);
      expect(back.salesPhone, '0240000000');
    });
  });

  group('CheckoutResult / PaymentStatus', () {
    test('needsPayment only with an authorization URL', () {
      expect(const CheckoutResult(reference: 'r', activated: true).needsPayment,
          isFalse);
      expect(
          const CheckoutResult(
                  reference: 'r', authorizationUrl: 'https://checkout.paystack.co/x')
              .needsPayment,
          isTrue);
      expect(const CheckoutResult(reference: 'r').needsPayment, isFalse);
    });

    test('payment status classification', () {
      final ok = PaymentStatus.fromJson({
        'intent': {'reference': 'r1', 'status': 'succeeded'},
        'wallet': {
          'wallets': [
            {'creditType': aiMarkingCredit, 'available': 50},
          ],
        },
      });
      expect(ok.succeeded, isTrue);
      expect(ok.failed, isFalse);
      expect(ok.wallet.of(aiMarkingCredit).available, 50);

      for (final st in ['failed', 'expired', 'abandoned']) {
        final f = PaymentStatus.fromJson({
          'intent': {'reference': 'r1', 'status': st},
        });
        expect(f.failed, isTrue, reason: st);
        expect(f.succeeded, isFalse, reason: st);
      }
      final pending = PaymentStatus.fromJson({
        'intent': {'reference': 'r1', 'status': 'processing'},
      });
      expect(pending.succeeded, isFalse);
      expect(pending.failed, isFalse);
    });
  });

  test('AppRole.expert parses from the backend role key', () {
    expect(AppRole.values.map((r) => r.key).toList(), contains('expert'));
  });
}
