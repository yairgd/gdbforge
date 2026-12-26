/* A program built twice under different names, to debug two executables in one GDB.
 * Build: gcc -g -O0 node.c -o controller && gcc -g -O0 node.c -o worker */
#include <stdio.h>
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

    for (int i = 0; i < 100; i++)
        step_once(name, i);
    return 0;
}
