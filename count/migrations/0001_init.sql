-- One row a day for each number. "day" is days since 1970, UTC. Gone after 90 days (src/days.ts).
create table "used" ("number" text not null, "day" integer not null, "version" text not null, "macos" text not null, "chip" text not null, "browser" integer not null, "agent" integer not null, primary key ("number", "day")) without rowid;
create index "used_day_idx" on "used" ("day");

-- What stays: how many, by day, and no number.
create table "total" ("day" integer not null, "what" text not null, "count" integer not null, primary key ("day", "what")) without rowid;
