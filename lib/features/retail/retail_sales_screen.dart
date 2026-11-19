import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/retail.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'retail_repository.dart';

/// The counter's sales register (parity Phase 6c): what was sold, the basket
/// offer that applied, how it was paid and the till entry the server wrote.
class RetailSalesScreen extends StatefulWidget {
  const RetailSalesScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<RetailSalesScreen> createState() => _RetailSalesScreenState();
}

class _RetailSalesScreenState extends State<RetailSalesScreen> {
  late final RetailRepository _repo = RetailRepository(client: widget.client);

  List<RetailSale> _sales = const [];
  bool _loading = true;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  @override
  void initState() {
    super.initState();
    if (_online) _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final sales = await _repo.sales();
      if (!mounted) return;
      setState(() {
        _sales = sales;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e;
        _loading = false;
      });
    }
  }

  int get _revenue => _sales.fold(0, (sum, s) => sum + s.total);

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Retail Sales',
        subtitle: '${_sales.length} sales · $_revenue GHS',
        actions: [
          if (_online)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _load,
            ),
        ],
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'The register needs the school server',
              message: 'A sale and its till entry are one server write.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load the sales register.',
                      onRetry: _load,
                    )
                  : _sales.isEmpty
                      ? const SvEmptyState(
                          icon: Icons.point_of_sale_outlined,
                          title: 'No retail sales yet',
                          message: 'Take a payment at the counter and it '
                              'appears here with its till entry.',
                        )
                      : RefreshIndicator(
                          onRefresh: _load,
                          child: ListView(
                            padding: const EdgeInsets.only(bottom: 48),
                            children: [for (final s in _sales) _tile(s)],
                          ),
                        ),
    );
  }

  Widget _tile(RetailSale s) {
    return ListTile(
      onTap: () => showDialog<void>(
        context: context,
        builder: (_) => _SaleDetailDialog(sale: s),
      ),
      leading: CircleAvatar(
        backgroundColor: AppColors.brand.withValues(alpha: .12),
        child: Icon(Icons.point_of_sale_outlined, color: AppColors.brand),
      ),
      title: Text('${s.total} GHS',
          style: const TextStyle(fontWeight: FontWeight.w800)),
      subtitle: Text([
        s.at,
        s.methodLabel,
        '${s.units} item(s)',
        if (s.reference.isNotEmpty) s.reference,
      ].join(' · ')),
      trailing: s.discount > 0
          ? Text('-${s.discount}',
              style: TextStyle(color: AppColors.muted, fontSize: 12))
          : null,
    );
  }
}

class _SaleDetailDialog extends StatelessWidget {
  const _SaleDetailDialog({required this.sale});

  final RetailSale sale;

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text('Sale ${sale.id}'),
      content: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (sale.customer.isNotEmpty)
              Text('Customer ${sale.customer}',
                  style: TextStyle(color: AppColors.muted, fontSize: 12.5)),
            if (sale.studentId.isNotEmpty)
              Text('Pupil ${sale.studentId}',
                  style: TextStyle(color: AppColors.muted, fontSize: 12.5)),
            const SizedBox(height: 6),
            for (final line in sale.lines)
              Padding(
                padding: const EdgeInsets.only(bottom: 6),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        '${line.quantity} × ${line.productName}',
                        style: const TextStyle(fontSize: 13),
                      ),
                    ),
                    Text('${line.total} GHS',
                        style: const TextStyle(
                            fontSize: 13, fontWeight: FontWeight.w700)),
                  ],
                ),
              ),
            const Divider(),
            Text('Subtotal ${sale.subtotal} GHS'),
            if (sale.lineDiscount > 0)
              Text('Line discounts -${sale.lineDiscount} GHS'),
            if (sale.basketDiscount > 0)
              Text('Basket offer -${sale.basketDiscount} GHS'),
            Text('Total ${sale.total} GHS',
                style: const TextStyle(fontWeight: FontWeight.w800)),
            const SizedBox(height: 4),
            Text('${sale.methodLabel} · paid ${sale.amountPaid} · '
                'change ${sale.change}'),
            if (sale.tillMovementId.isNotEmpty)
              Text('Till entry ${sale.tillMovementId}',
                  style: TextStyle(color: AppColors.muted, fontSize: 11.5)),
            if (sale.soldBy.isNotEmpty)
              Text('Sold by ${sale.soldBy}',
                  style: TextStyle(color: AppColors.muted, fontSize: 11.5)),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Close'),
        ),
      ],
    );
  }
}
