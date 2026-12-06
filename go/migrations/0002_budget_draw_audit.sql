-- Preserve the audit and budget schema from the retired .NET application.
-- All operations are idempotent for existing Go deployments.
ALTER TABLE "Games" ADD COLUMN IF NOT EXISTS "BudgetMinor" bigint NOT NULL DEFAULT 0;
ALTER TABLE "Games" ADD COLUMN IF NOT EXISTS "Currency" varchar(3) NOT NULL DEFAULT 'EUR';
ALTER TABLE "Games" ADD COLUMN IF NOT EXISTS "BudgetNote" varchar(500) NOT NULL DEFAULT '';
DO $$ BEGIN
  ALTER TABLE "Games" ADD CONSTRAINT "nonnegative_budget" CHECK ("BudgetMinor" >= 0);
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;
ALTER TABLE "Draws" ADD COLUMN IF NOT EXISTS "InputDigest" varchar(64) NOT NULL DEFAULT '';
ALTER TABLE "Draws" ADD COLUMN IF NOT EXISTS "ResultDigest" varchar(64) NOT NULL DEFAULT '';
ALTER TABLE "Draws" ADD COLUMN IF NOT EXISTS "ParticipantCount" integer NOT NULL DEFAULT 0;
ALTER TABLE "Draws" ADD COLUMN IF NOT EXISTS "ExclusionCount" integer NOT NULL DEFAULT 0;
ALTER TABLE "Draws" ADD COLUMN IF NOT EXISTS "PublishedAt" timestamptz NOT NULL DEFAULT NOW();
