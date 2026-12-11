CREATE TABLE "GameGiftGraphs" (
 "GameId" uuid PRIMARY KEY REFERENCES "Games"("Id") ON DELETE CASCADE,
 "Visibility" text NOT NULL CHECK ("Visibility" IN ('owner', 'participants')),
 "Snapshot" jsonb NOT NULL
);
