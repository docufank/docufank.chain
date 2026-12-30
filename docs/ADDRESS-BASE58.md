# DOCUFANK Base58Check address interoperability

The wallet package now exposes a pure-Go Base58Check codec compatible with the format documented by bitcoin/libbase58:

- payload format: one version byte, payload bytes, and the first four bytes of double SHA-256(version || payload);
- EncodeBase58Check and DecodeBase58Check expose the generic codec;
- EncodeAddressBase58 and DecodeAddressBase58 convert the current DOCU address hash to and from a Base58Check display alias.

The implementation is Go-native to keep Windows, Linux, and macOS builds free of CGO and external C build dependencies. It implements the same Base58Check wire format rather than linking the archived C library.

## Compatibility

The canonical DOCU address remains df1 followed by 40 hexadecimal characters. Existing wallet files, transaction outputs, Genesis allocations, and V2 chain data continue to use that canonical representation.

No default Base58 version byte is assigned. Callers must pass the version explicitly. A network-wide version byte must be selected and documented before Base58 strings are accepted as canonical transaction addresses. This avoids silently changing address identity or creating cross-network address collisions.

Base58 aliases are currently for display/interoperability only; they do not change transaction serialization or consensus validation.