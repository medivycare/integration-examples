# Atlas config. `make migrate-diff name=<x>` turns db/schema.sql into a new file
# in db/migrations; `make migrate` applies them to DATABASE_PATH.
env "local" {
  src = "file://db/schema.sql"
  dev = "sqlite://dev?mode=memory"
  migration {
    dir = "file://db/migrations"
  }
}
