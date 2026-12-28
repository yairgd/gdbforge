#!/bin/sh
set -e
cd "$(dirname "$0")"
gcc -g -O0 fork.c -o fork
gcc -g -O0 forkpty.c -o forkpty -lutil
gcc -g -O0 node.c -o controller
gcc -g -O0 node.c -o worker
