# Health Security Risk Engine

This package is the first executable foundation for the docufank Health & Medical Security track.

## What it does

- Scores healthcare security events using deterministic, explainable rules.
- Detects large authorized exports, repeated denied access, privileged actions without MFA, and events from untrusted or unknown sources.
- Separates activity by tenant and pseudonymous actor reference.
- Uses a configurable sliding time window and bounded actor-state capacity.
- Returns a risk score, severity, reason codes, and a recommendation to route qualifying events to authorized security review.

## What it does not do

- It does not inspect patient records or medical payloads.
- It does not identify a person or determine whether an actor is malicious.
- It does not block accounts, deny clinical access, change medical-device settings, or initiate incident response.
- It does not persist events or provide a complete audit trail.
- It is not an AI/ML model, clinical decision-support system, medical device, or certified healthcare product.

## Privacy contract

Integrations must submit only operational metadata. TenantRef and ActorRef must be opaque, institution-generated pseudonymous references. Never send names, national identity numbers, medical record numbers, email addresses, IP addresses, patient data, biometrics, credentials, tokens, or raw device identifiers.

This package cannot determine whether an arbitrary reference is truly anonymized. Pseudonymization and re-identification controls are the responsibility of the integrating institution.

## Example

    engine := healthsecurity.New(healthsecurity.Config{
        Window:              10 * time.Minute,
        BulkExportThreshold: 100,
        DeniedAttemptLimit:  3,
        MaxActors:           10000,
    })

    assessment, err := engine.Analyze(healthsecurity.Event{
        TenantRef:       "tenant-pseudonym",
        ActorRef:        "actor-pseudonym",
        ResourceClass:   "medical_record",
        Action:          healthsecurity.ActionExport,
        Outcome:         healthsecurity.OutcomeAllowed,
        SourceTrust:     healthsecurity.SourceUntrusted,
        MFAUsed:         true,
        RecordsAffected: 250,
        OccurredAt:      time.Now(),
    })

The returned assessment is a security signal only. The integrating institution must apply its own authorization policy and human-reviewed incident procedures.

## Validation

Run:

    go test ./internal/healthsecurity
    go test -race ./internal/healthsecurity
    go vet ./internal/healthsecurity
