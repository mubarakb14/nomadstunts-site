#!/bin/sh
# Apache starts this for every page; it hands over to the Go program next to it.
# Shared hosting caps the account's processes and counts every thread. Go starts threads per CPU
# core (about 20 on a large server), so some 20 parallel requests hit the cap and failed with
# HTTP 500. One request needs one core: 3 threads. The limit has to be set before Go starts.
# Apache (suexec) runs the script from its own folder and passes the name without a path.
case $0 in */*) cd "${0%/*}" ;; esac
GOMAXPROCS=1 exec ./nomad
