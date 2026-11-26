import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// The bearer token is a live credential for the whole school account, so it
/// lives in the platform keystore/keychain, not in SharedPreferences.
///
/// SharedPreferences remains a migration path and a graceful fallback for
/// platforms where secure storage is unavailable (unit tests, a Linux desktop
/// without libsecret, or a browser that refuses the WebCrypto backend). A
/// token written by an older build is moved out of prefs the first time it is
/// read. [debugPrint] records the fallback without printing the token.
class SecureTokenStore {
  const SecureTokenStore();

  static const key = 'solvanta.api_token';
  static const _secure = FlutterSecureStorage();
  static bool _secureUnavailable = false;

  Future<void> write(String? token) async {
    final prefs = await SharedPreferences.getInstance();
    if (token == null || token.isEmpty) {
      if (!_secureUnavailable) {
        try {
          await _secure.delete(key: key);
        } catch (e) {
          // A failed delete must not leave a live token behind. Writing an
          // empty sentinel is a second chance; read() treats it as absent.
          try {
            await _secure.write(key: key, value: '');
          } catch (_) {
            _secureUnavailable = true;
            debugPrint('[SecureTokenStore] delete fell back to prefs: $e');
          }
        }
      }
      await prefs.remove(key);
      return;
    }

    if (!_secureUnavailable) {
      try {
        await _secure.write(key: key, value: token);
        // Do not leave a copy in the less-protected preferences file.
        await prefs.remove(key);
        return;
      } catch (e) {
        _secureUnavailable = true;
        debugPrint('[SecureTokenStore] write fell back to prefs: $e');
      }
    }
    await prefs.setString(key, token);
  }

  Future<String?> read() async {
    if (!_secureUnavailable) {
      try {
        final value = await _secure.read(key: key);
        if (value != null && value.isNotEmpty) return value;
      } catch (e) {
        _secureUnavailable = true;
        debugPrint('[SecureTokenStore] read fell back to prefs: $e');
      }
    }

    final prefs = await SharedPreferences.getInstance();
    final legacy = prefs.getString(key);
    if (legacy == null || legacy.isEmpty) return null;

    // One-time migration: move the old prefs token into secure storage.
    if (!_secureUnavailable) {
      try {
        await _secure.write(key: key, value: legacy);
        await prefs.remove(key);
      } catch (e) {
        _secureUnavailable = true;
        debugPrint('[SecureTokenStore] migration fell back to prefs: $e');
      }
    }
    return legacy;
  }
}
