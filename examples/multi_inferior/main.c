/* Three processes: main forks two children, and each one execs its own binary,
 * so GDB lists them by name. Build with ./build.sh and run from this directory. */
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

    const char *paths[] = { "./worker_a", "./worker_b" };
    const char *steps[] = { "3", "4" };

    for (int i = 0; i < 2; i++) {
        if (fork() == 0) {
            execl(paths[i], names[i], names[i], steps[i], (char *)NULL);
            perror(paths[i]);
            _exit(127);
        }
    }
    work("main", 10);
    while (wait(NULL) > 0)
        ;
    return 0;
}
