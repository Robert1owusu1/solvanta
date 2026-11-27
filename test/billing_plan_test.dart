import 'package:flutter_test/flutter_test.dart';

import 'package:solvanta/core/models/billing.dart';
import 'package:solvanta/core/models/capabilities.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/school.dart';
import 'package:solvanta/features/home/dashboards.dart';

/// Plan gating on the client: a plan only blocks actions/modules once billing
/// is live, and the module grid follows the same feature keys the API does.
void main() {
  MyBilling billing({
    String mode = 'live',
    bool liveOn = true,
    String kind = 'independent',
    Map<String, bool> features = const {},
  }) =>
      MyBilling(
        billingMode: mode,
        liveOn: liveOn,
        liveStartDate: '',
        schoolKind: kind,
        canManagePlan: true,
        plan: Plan(
          id: 'plan-test',
          name: 'Test plan',
          kind: kind,
          features: features,
          limits: const {'max_students': null},
        ),
        peakStudents: 12,
        previewMonthPesewas: 0,
        previewTermPesewas: 0,
      );

  tearDown(() {
    Capabilities.currentKind = SchoolKind.school;
    Capabilities.applyBilling(null);
  });

  group('Capabilities.featureAllowed', () {
    test('testing mode keeps every feature open even when the plan lacks it',
        () {
      Capabilities.currentKind = SchoolKind.independent;
      Capabilities.applyBilling(billing(mode: 'testing', liveOn: false));
      expect(Capabilities.current(Feature.markingAi), isTrue);
    });

    test('live mode blocks a feature the plan does not include', () {
      Capabilities.currentKind = SchoolKind.independent;
      Capabilities.applyBilling(billing(features: {
        Feature.studentsRegister: true,
        Feature.markingAi: false,
      }));
      expect(Capabilities.current(Feature.studentsRegister), isTrue);
      expect(Capabilities.current(Feature.markingAi), isFalse);
    });

    test('live mode before the start date does not enforce yet', () {
      Capabilities.currentKind = SchoolKind.independent;
      Capabilities.applyBilling(billing(liveOn: false, features: {}));
      expect(Capabilities.current(Feature.markingAi), isTrue);
    });

    test('the workspace kind still wins over a generous plan', () {
      Capabilities.currentKind = SchoolKind.independent;
      Capabilities.applyBilling(billing(features: {Feature.fees: true}));
      expect(Capabilities.current(Feature.fees), isFalse,
          reason: 'an independent workspace never gets fees');
    });
  });

  group('module grid follows the plan', () {
    test('hides only the modules whose feature is off', () {
      Capabilities.currentKind = SchoolKind.independent;
      Capabilities.applyBilling(billing(features: {
        Feature.studentsRegister: true,
        Feature.classesManage: true,
        Feature.assessmentsCreate: true,
        Feature.markingAi: false,
        Feature.questionBank: false,
        Feature.aiQuestionGen: false,
        Feature.analyticsClass: false,
      }));
      final labels =
          modulesFor(AppRole.schoolAdmin).map((m) => m.label).toList();
      expect(labels, contains('Students'));
      expect(labels, contains('Assessments'));
      expect(labels, contains('My Plan'));
      expect(labels, isNot(contains('Mark Work')));
      expect(labels, isNot(contains('Question Bank')));
      expect(labels, isNot(contains('AI Question Generator')));
      expect(labels, isNot(contains('Analytics')));
    });

    test('a normal school follows its own plan, not the independent denials',
        () {
      Capabilities.currentKind = SchoolKind.school;
      Capabilities.applyBilling(billing(
          kind: 'school',
          features: const {Feature.fees: true, Feature.markingAi: false}));
      final labels =
          modulesFor(AppRole.schoolAdmin).map((m) => m.label).toList();
      expect(labels, contains('Fees & Payments'),
          reason: 'a school plan may include fees; only independent denies it');
      expect(labels, isNot(contains('Mark Work')),
          reason: 'the live plan still applies to a school');
      expect(labels, isNot(contains('My Plan')),
          reason: 'a school plan is arranged with sales, not self-service');
    });
  });

  group('MyBilling JSON', () {
    test('parses the current plan, subscription, usage and available plans', () {
      final b = MyBilling.fromJson({
        'billingMode': 'live',
        'liveOn': true,
        'schoolKind': 'independent',
        'canManagePlan': true,
        'paymentProvider': 'mock',
        'teachers': 3,
        'plan': {
          'id': 'plan-independent-pro',
          'name': 'Independent — Pro',
          'kind': 'independent',
          'isFreeTier': false,
          'pricePerStudentMonth': 200,
          'pricePerStudentTerm': 500,
          'features': {Feature.markingAi: true},
          'limits': {'max_students': 50},
        },
        'subscription': {
          'planId': 'plan-independent-pro',
          'status': 'active',
          'billingCycle': 'term',
          'periodEnd': '2027-02-07',
        },
        'usage': {
          'peakStudents': 12,
          'classes': 3,
          'aiPages': 9,
          'exports': 2,
        },
        'preview': {'month': 2400, 'term': 6000},
        'availablePlans': [
          {
            'id': 'plan-independent-testing',
            'name': 'Independent — Free',
            'kind': 'independent',
            'isFreeTier': true,
            'features': {},
          },
          {
            'id': 'plan-independent-pro',
            'name': 'Independent — Pro',
            'kind': 'independent',
            'features': {},
          },
        ],
      });
      expect(b.isTesting, isFalse);
      expect(b.liveOn, isTrue);
      expect(b.canManagePlan, isTrue);
      expect(b.plan.id, 'plan-independent-pro');
      expect(b.plan.isPaid, isTrue);
      expect(b.plan.limitLabel('max_students'), '50');
      expect(b.subscriptionStatus, 'active');
      expect(b.billingCycle, 'term');
      expect(b.periodEnd, '2027-02-07');
      expect(b.peakStudents, 12);
      expect(b.classes, 3);
      expect(b.teachers, 3);
      expect(b.aiPages, 9);
      expect(b.exports, 2);
      expect(b.availablePlans, hasLength(2));
      expect(b.availablePlans.first.isFreeTier, isTrue);
    });

    test('a NULL limit reads as Unlimited', () {
      const plan = Plan(
        id: 'p',
        name: 'P',
        limits: {'max_students': null},
      );
      expect(plan.limitLabel('max_students'), 'Unlimited');
      expect(plan.limitLabel('not_set'), 'Unlimited');
    });
  });
}
