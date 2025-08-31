#!/bin/sh
set -e
./aria.sh
echo "Started aria2c daemon."
exec ./server
