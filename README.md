# REST API for mirror service

## To run migrations inside docker container

1. Run and note the network ID from the command:

```bash
sudo docker network ls
```

2. Then run the migration:

```bash
sudo docker run --rm --network file-mirror_default -v $(pwd)/migrations:/migrations   migrate/migrate   -path=/migrations   -database "postgres://example:example@postgres:5432/db?sslmode=disable" up
```
