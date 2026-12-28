#!/bin/sh
set -e
cd "$(dirname "$0")"
gcc -g -O0 main.c -o main
gcc -g -O0 forkpty.c -o forkpty -lutil
gcc -g -O0 node.c -o controller
gcc -g -O0 node.c -o worker
gcc -g -O0 node.c -o worker_a
gcc -g -O0 node.c -o worker_b
