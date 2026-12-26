# Quantum Defense (local peer protection)

The quantumdefense package is a defensive peer-abuse control. Despite the project-facing name, it does not implement quantum computing, quantum key distribution, or post-quantum cryptography.

## Current capabilities

- Classifies explicit peer threat signals.
- Counts observations per peer within a configurable time window.
- Applies bounded, in-memory quarantine after a threshold is reached.
- Emits newline-delimited JSON audit events to an optional caller-provided writer.
- Bounds tracked peer state with MaxPeers and prunes expired entries.

## Integration contract

The networking layer must call Guard.Observe after it has identified a malformed message, invalid signature, protocol violation, or excessive request pattern. When Decision.Allowed is false, the caller should close or reject that peer connection. This package deliberately does not execute shell commands, modify host firewall rules, scan external hosts, or retaliate against remote systems.

## Limitations

- Quarantine is process-local and is lost on restart.
- No automatic integration with the legacy P2P node or V2 networking is enabled by this package.
- No cryptographic algorithm is changed; do not advertise this as quantum-resistant.
- Audit writer lifecycle, rotation, access control, and durable storage are the caller's responsibility.
- This is a first defensive building block, not a security audit or production-ready network shield.
