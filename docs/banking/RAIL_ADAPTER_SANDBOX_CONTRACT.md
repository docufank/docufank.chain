# DOCUFANK Institutional Rail Adapter & Sandbox Contract

## Scope

Phase 5 adds a bank-agnostic rail adapter boundary. It is a sandbox contract,
not a live payment connector, participant certification, or authorization to
move funds. NewProductionClient remains disabled.

## Adapter separation

- BI-FAST uses NewBIFASTSandboxAdapter.
- BI-RTGS uses NewBIRTGSSandboxAdapter.
- International schemes use NewInternationalSandboxAdapter as a generic
  integration contract. It is not a SWIFT, SEPA, Fedwire, or other network
  implementation and does not claim scheme membership or certification.
- Each adapter is bound to exactly one rail. Cross-rail requests are rejected.
- A verifier is mandatory at construction; request expiry, digest, signature evidence and verifier policy are checked before the gateway is called.
- Each gateway must explicitly report EnvironmentSandbox and
  SandboxOnly() == true. This marker is an adapter assertion, not proof of
  endpoint identity. Deployment must separately review DNS, TLS trust roots,
  certificate identity, endpoint ownership, firewall policy, credentials and
  participant sandbox authorization.

## Submission and status inquiry

- The adapter makes one submission attempt and never retries automatically.
- A timeout, cancellation after request transmission, or connection failure
  is an uncertain outcome. The returned state is unknown.
- Operators must query status using the same participant ID, idempotency key
  and canonical request digest before deciding whether another action is safe.
- A status response with a different rail or digest is rejected; malformed digest encoding is rejected before inquiry.
- A gateway must implement durable idempotency: same participant + key +
  digest returns the original reference; same key with a different digest is
  rejected. The gateway must retain this mapping for the participant-agreed
  replay/retention window.
- The current SDK adapter contract does not itself provide a durable
  idempotency database, retry scheduler, certificate pinning manager, or
  reconciliation database. Those belong in a separately reviewed connector
  implementation and must be tested before sandbox certification.

## Transport security and isolation

A production-quality sandbox connector must additionally provide:
- pinned TLS policy and participant-specific trust roots;
- explicit endpoint allowlisting and certificate rotation procedures;
- mTLS where required by the participant;
- bounded request/response sizes, strict XML/XSD and business-rule validation;
- per-participant/rail rate limits, concurrency limits, deadlines and circuit
  breakers;
- redacted logs and tamper-evident audit records;
- credentials from an institution-approved secret manager/HSM integration,
  never from source control;
- separate sandbox credentials, network segments and deployment identities;
- startup and deployment checks that fail closed if an endpoint is not on the
  approved sandbox allowlist.

A boolean SandboxOnly() flag alone is not a security boundary.

## Certification gates

Before connecting an official BI-FAST or BI-RTGS sandbox, obtain the relevant
participant authorization, technical integration pack, test credentials,
message usage guidelines, endpoint and certificate details, test cases and
operational contacts. Validate positive and negative cases with the
participant. No official endpoint or credential is assumed by this repository.

International network adapters require their own scheme membership,
participant approval, message profile, certification and legal/compliance
review. The generic OTHER adapter is only a contract for that work.

## Not implemented

- No BI-FAST, BI-RTGS, SWIFT, SEPA, Fedwire or other live endpoint.
- No actual official sandbox endpoint, credential or participant test result.
- No durable production idempotency store, automatic retry scheduler or
  reconciliation engine in this phase.
- No production transport, production switch, settlement guarantee or money
  movement.
- No change to DOCUFANK consensus, genesis, monetary policy or founder wallet.

## Tests

The package tests exercise rail binding, sandbox environment rejection,
single-attempt behavior on uncertain submission, status inquiry and digest
binding. They use in-memory fixtures only; they do not certify an external
participant connector.
