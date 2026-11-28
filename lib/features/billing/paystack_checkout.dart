import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';
import 'package:webview_flutter/webview_flutter.dart';

import '../../core/api/api_client.dart';
import '../../core/api/remote_data_source.dart';
import '../../core/models/billing.dart';
import '../../core/ui/ui_kit.dart';

/// Outcome of a checkout as far as the app can tell. `pending` means Paystack
/// has not confirmed yet (common with mobile money); the webhook will finish
/// it server-side and the wallet/plan updates without any further action.
enum CheckoutOutcome { succeeded, pending, failed, cancelled }

/// Runs one Paystack checkout end to end: start on the server, open the
/// Paystack page, then confirm with the server. The app never decides that a
/// payment succeeded — only `GET /api/billing/verify/:reference` does.
Future<CheckoutOutcome> runPaystackCheckout(
  BuildContext context, {
  required RemoteDataSource remote,
  String? planId,
  String? topupPackId,
  String billingCycle = 'month',
}) async {
  final CheckoutResult start;
  try {
    start = await remote.startCheckout(
        planId: planId, topupPackId: topupPackId, billingCycle: billingCycle);
  } on ApiException catch (e) {
    if (context.mounted) svSnack(context, e.message, error: true);
    return CheckoutOutcome.failed;
  }
  if (start.activated) return CheckoutOutcome.succeeded;
  if (!start.needsPayment) return CheckoutOutcome.failed;
  if (!context.mounted) return CheckoutOutcome.cancelled;

  if (kIsWeb) {
    final ok = await launchUrl(Uri.parse(start.authorizationUrl),
        webOnlyWindowName: '_blank');
    if (!ok) {
      if (context.mounted) {
        svSnack(context, 'Could not open the Paystack page.', error: true);
      }
      return CheckoutOutcome.failed;
    }
  } else {
    // Even when the payer closes the page early we verify: a mobile-money
    // approval on the phone can complete after the page is gone.
    await Navigator.of(context).push<bool>(MaterialPageRoute(
      fullscreenDialog: true,
      builder: (_) => PaystackWebView(url: start.authorizationUrl),
    ));
  }
  if (!context.mounted) return CheckoutOutcome.pending;
  return await showDialog<CheckoutOutcome>(
        context: context,
        barrierDismissible: false,
        builder: (_) => _VerifyDialog(remote: remote, reference: start.reference),
      ) ??
      CheckoutOutcome.pending;
}

/// The hosted Paystack page. Paystack redirects to the callback URL (or to
/// `standard.paystack.co/close`) when the payer finishes; either ends it.
class PaystackWebView extends StatefulWidget {
  const PaystackWebView({super.key, required this.url});

  final String url;

  @override
  State<PaystackWebView> createState() => _PaystackWebViewState();
}

class _PaystackWebViewState extends State<PaystackWebView> {
  late final WebViewController _controller;
  bool _loading = true;

  bool _isExit(String url) {
    final uri = Uri.tryParse(url);
    if (uri == null) return false;
    if (uri.host == 'standard.paystack.co' && uri.path.contains('close')) return true;
    // Any redirect carrying Paystack's reference back to us is the callback.
    final leavingPaystack = !uri.host.endsWith('paystack.co') &&
        !uri.host.endsWith('paystack.com');
    return leavingPaystack &&
        (uri.queryParameters.containsKey('reference') ||
            uri.queryParameters.containsKey('trxref'));
  }

  @override
  void initState() {
    super.initState();
    _controller = WebViewController()
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..setNavigationDelegate(NavigationDelegate(
        onPageFinished: (_) {
          if (mounted) setState(() => _loading = false);
        },
        onNavigationRequest: (req) {
          if (_isExit(req.url)) {
            Navigator.of(context).pop(true);
            return NavigationDecision.prevent;
          }
          return NavigationDecision.navigate;
        },
      ))
      ..loadRequest(Uri.parse(widget.url));
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('Secure payment'),
        leading: IconButton(
          icon: const Icon(Icons.close),
          tooltip: 'Close',
          onPressed: () => Navigator.of(context).pop(),
        ),
      ),
      body: Stack(children: [
        WebViewWidget(controller: _controller),
        if (_loading) const LinearProgressIndicator(),
      ]),
    );
  }
}

class _VerifyDialog extends StatefulWidget {
  const _VerifyDialog({required this.remote, required this.reference});

  final RemoteDataSource remote;
  final String reference;

  @override
  State<_VerifyDialog> createState() => _VerifyDialogState();
}

class _VerifyDialogState extends State<_VerifyDialog> {
  static const _attempts = 20; // ~60 seconds at 3s intervals
  Timer? _timer;
  int _tries = 0;
  String _message = 'Confirming your payment with Paystack…';
  bool _done = false;

  @override
  void initState() {
    super.initState();
    _check();
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  Future<void> _check() async {
    _tries++;
    try {
      final status = await widget.remote.verifyPayment(widget.reference);
      if (!mounted) return;
      if (status.succeeded) return _finish(CheckoutOutcome.succeeded);
      if (status.failed) {
        setState(() {
          _done = true;
          _message = 'The payment was not completed. No money was taken.';
        });
        return;
      }
    } on ApiException catch (e) {
      // 402/409 are final answers from the server (failed, mismatch); a
      // network blip or a not-yet-settled transaction is retried.
      if (!mounted) return;
      if (e.statusCode == 402 || e.statusCode == 409) {
        setState(() {
          _done = true;
          _message = e.message;
        });
        return;
      }
    }
    if (_tries >= _attempts) {
      setState(() {
        _done = true;
        _message = 'Paystack has not confirmed yet. Mobile-money approvals can '
            'take a few minutes — your account updates automatically once it '
            'does. Reference: ${widget.reference}';
      });
      return;
    }
    _timer = Timer(const Duration(seconds: 3), _check);
  }

  void _finish(CheckoutOutcome outcome) {
    _timer?.cancel();
    if (mounted) Navigator.of(context).pop(outcome);
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Payment'),
      content: Row(children: [
        if (!_done) ...[
          const SizedBox(
              width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2.5)),
          const SizedBox(width: 14),
        ],
        Expanded(child: Text(_message)),
      ]),
      actions: [
        if (_done)
          TextButton(
            onPressed: () => _finish(_message.startsWith('Paystack has not')
                ? CheckoutOutcome.pending
                : CheckoutOutcome.failed),
            child: const Text('Close'),
          )
        else
          TextButton(
            onPressed: () => _finish(CheckoutOutcome.pending),
            child: const Text('Check later'),
          ),
      ],
    );
  }
}
