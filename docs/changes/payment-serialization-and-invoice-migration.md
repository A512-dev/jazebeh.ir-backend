# Payment posting, campaign refunds and invoice migration replay

Fiat, admin and crypto recharges lock all participating wallets in ascending ID order before reading balances. Each role reads its balance immediately before posting, including when two roles share a wallet. Admin recharge retries hold the idempotency lock until commit. Atipay callbacks lock the payment request before checking its status.

Campaign finalization records the calculated unit price with the frozen budget. Undelivered-message reconciliation uses that price, reconstructs the historical price for older freezes with sufficient pricing data, and retries failed database reads. Previously completed refunds require a separate ledger review to determine any adjustment.

The deployed 0187 SQL is preserved. The production initializer serializes pending 0187 attempts and stops on ambiguous sequence history. Migration 0197 enforces the sequence floor while preserving issued numbers and the current position. See the [0187 recovery procedure](../../migrations/README.md#0187-recovery-and-migration-0197).
