# docufank - Fractal Bitcoin Integration

## Project identity

- Native blockchain: docufank
- Native asset: DOCU
- Fractal representation: DOCUFANK
- Fractal token candidate: CAT20
- Bridge strategy: audited lock-and-mint / burn-and-release

## Supply rules

Native maximum supply:
21,000,000 DOCU.

Genesis allocation:
7,000,000 DOCU.

Maximum mining allocation:
14,000,000 DOCU.

Native precision:
1 DOCU = 100,000,000 duf.

The Fractal representation must never create an
unbacked supply.

Target accounting invariant:

Fractal DOCUFANK outstanding
<= verified native DOCU locked in escrow.

## Bridge architecture

1. Native lock transaction.
2. Native block inclusion and finality verification.
3. Independent bridge proof verification.
4. CAT20 mint authorization.
5. Fractal burn verification.
6. Fractal block finality verification.
7. Native release authorization.

## Security requirements

- Persistent transfer journal.
- Unique transfer identifiers.
- Monotonic nonces.
- Replay protection.
- Reorganization handling.
- Independent verifier.
- Multi-party authorization.
- Emergency pause.
- Daily transfer limits.
- Audit logs.
- Independent security audit.

No mainnet minting or release before audit approval.

## Important

This document is an implementation specification.
It does not claim that a production bridge exists.
