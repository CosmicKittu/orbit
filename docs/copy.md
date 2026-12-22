# A copy on the web

Optional. It lets you read Orbit from anywhere and save a thought there. The laptop stays the main copy: everything else is changed on it.

**What goes there:** everything in Orbit except keys, folder paths, paired devices and what was sent to AI. It is encrypted on the way and in the database. The server has to decrypt it to show it to you, so you do trust the company that runs the server.

## Set it up on Render

You need a free [Render](https://render.com) account and a free PostgreSQL from [Neon](https://neon.com). Render's own free database is deleted after 30 days, so don't use that one.

1. **Neon:** create a project and copy its connection string. It starts with `postgresql://` and contains `sslmode=require`.
2. **Orbit on the laptop:** Integrations, "A copy on the web", "Set up a copy". Copy the key. It is shown once.
3. **Render:** New, Blueprint, choose this repository. Render asks for three values:
   - `ORBIT_COPY_KEY`: the key from step 2
   - `ORBIT_COPY_PASSWORD`: a password of at least 12 characters, for signing in
   - `DATABASE_URL`: the connection string from step 1
4. **Orbit again:** enter the address Render shows, such as `https://orbit-copy.onrender.com`, and save.

The copy is updated every 15 minutes while the laptop is on.

## Keeping it awake

Render's free servers sleep after 15 minutes without visitors, and then take about a minute to wake. If you use a ping, point it at `/healthz`. One server that never sleeps uses at most 744 of the 750 free hours a month, so it only fits if it is your only free one. `/healthz` doesn't touch the database, so Neon can still sleep.

## Turning it off

"Delete the copy" on the Integrations page empties the server's database and forgets the key. Then delete the service on Render. Changing `ORBIT_COPY_PASSWORD` signs every browser out.

## Any other server

```sh
docker build -t orbit-copy .
docker run -p 8080:8080 -e ORBIT_COPY_KEY=… -e ORBIT_COPY_PASSWORD=… -e DATABASE_URL=… orbit-copy
```

Put it behind HTTPS. Orbit refuses to send to an address without it, and browsers don't keep the sign-in without it.
