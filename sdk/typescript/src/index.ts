/** Typed API contracts. Server-side authorization remains authoritative. */

export type Rail = "BI-FAST" | "BI-RTGS" | "OTHER";
export type Environment = "sandbox" | "test" | "production";
export type PaymentStatus = "accepted" | "rejected" | "unknown" | "settled";

export interface Money {
  readonly currency: string;
  /** Exact integer minor units encoded as a decimal string for JSON safety. */
  readonly amountMinor: string;
}

export interface PaymentIntent {
  readonly version: 1;
  readonly participantId: string;
  readonly rail: Rail;
  readonly environment: "sandbox";
  readonly idempotencyKey: string;
  readonly money: Money;
  readonly debtorToken: string;
  readonly creditorToken: string;
  readonly expiresAt: string;
}

export interface PaymentResult {
  readonly participantId: string;
  readonly rail: Rail;
  readonly idempotencyKey: string;
  readonly status: PaymentStatus;
  readonly reference: string;
  readonly digestSha256: string;
}

export function validateMoney(value: Money): void {
  if (!/^[A-Z]{3}$/.test(value.currency)) {
    throw new TypeError("currency must be an uppercase ISO 4217 alpha code");
  }
  if (!/^[1-9][0-9]*$/.test(value.amountMinor)) {
    throw new TypeError("amountMinor must be a positive integer string");
  }
  if (value.amountMinor.length > 38) {
    throw new RangeError("amountMinor exceeds the supported integer bound");
  }
}

export function validateSandboxIntent(intent: PaymentIntent): void {
  if (intent.version !== 1 || intent.environment !== "sandbox") {
    throw new TypeError("only version 1 sandbox intents are accepted");
  }
  if (!/^[A-Za-z0-9._:-]{1,64}$/.test(intent.participantId)) {
    throw new TypeError("invalid participantId");
  }
  if (!/^[A-Za-z0-9._:-]{16,128}$/.test(intent.idempotencyKey)) {
    throw new TypeError("invalid idempotencyKey");
  }
  if (!["BI-FAST", "BI-RTGS", "OTHER"].includes(intent.rail)) {
    throw new TypeError("unsupported rail");
  }
  if (!intent.debtorToken || !intent.creditorToken ||
      intent.debtorToken.length > 128 || intent.creditorToken.length > 128) {
    throw new TypeError("invalid opaque party token");
  }
  const expiry = Date.parse(intent.expiresAt);
  if (!Number.isFinite(expiry) || expiry <= Date.now()) {
    throw new TypeError("intent must have a future expiry");
  }
  validateMoney(intent.money);
}
