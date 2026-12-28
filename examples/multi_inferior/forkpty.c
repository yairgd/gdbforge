/* A main process and one forked child, joined by a pseudo-terminal: the child
 * execs `ls`, the parent reads what it prints.
 * Build: gcc -g -O0 forkpty.c -o forkpty -lutil */
#include <pty.h> /* forkpty */
#include <stdio.h>
#include <unistd.h>

int main(void)
{
    int master;
    pid_t pid = forkpty(&master, NULL, NULL, NULL); /* pty pair + fork */

    if (pid == 0) { /* child: stdin/out/err are the pty slave */
        execlp("ls", "ls", "--color=always", "/", (char *)NULL);
        _exit(127);
    }

    /* parent: holds the master and reads what the child prints */
    char buf[256];
    ssize_t n;
    while ((n = read(master, buf, sizeof buf)) > 0) /* <= 0 (EIO) once the child exits */
        write(STDOUT_FILENO, buf, n);

    return 0;
}
