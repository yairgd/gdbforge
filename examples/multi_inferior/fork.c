/* One program, three processes: the parent forks two workers.
 * Build: gcc -g -O0 fork.c -o fork */
#include <stdio.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

static void step_once(const char *who, int i)
{
    printf("%s step %d (pid %d)\n", who, i, (int)getpid());
    fflush(stdout);
    sleep(1);
}

static void work(const char *who, int steps)
{
    for (int i = 0; i < steps; i++)
        step_once(who, i);
}

int main(void)
{
    const char *names[] = { "worker_a", "worker_b" };

    for (int i = 0; i < 2; i++) {
        if (fork() == 0) {
            work(names[i], 3 + i);
            return 0;
        }
    }
    work("parent", 10);
    while (wait(NULL) > 0)
        ;
    return 0;
}
