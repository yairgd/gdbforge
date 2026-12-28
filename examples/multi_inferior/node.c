/* A program built under several names, to debug different executables in one GDB.
 * Usage: <binary> [name [steps]]. Build with ./build.sh. */
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>

static void step_once(const char *name, int i)
{
    printf("%s step %d\n", name, i);
    fflush(stdout);
    sleep(1);
}

int main(int argc, char **argv)
{
    const char *name = argc > 1 ? argv[1] : argv[0];

    int steps = argc > 2 ? atoi(argv[2]) : 100;

    for (int i = 0; i < steps; i++)
        step_once(name, i);
    return 0;
}
