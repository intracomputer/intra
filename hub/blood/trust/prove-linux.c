// A stand-in for the browser, to ask the real hub to attach it and to press. Not part of Intra.
//   standin <hubfile> attach|press [--port=N] [--fd=N] [--stay]   what it does, then prints the hub's answer
//                                  [--wait=<file>]                 only once that file is there: time to replace the program
//   standin <hubfile> child|own-child attach|press                 the same from a child of itself, with or without --type=
//   standin <hubfile> hand <browser> attach|press                  listens, then becomes <browser> with the socket handed on
//   standin <hubfile> titled attach|press                          as a child of Chromium that outlived it: nothing above it
//                                                                  runs the browser, and its command line is one text with --type=
//   standin <hubfile> bound <program> attach|press                 runs <program> under the name "intra-browser (deleted)" in an
//                                                                  /opt/intra of a user namespace's own, cloned detached
//   standin <hubfile> over <folder> <mine> attach|press            runs the browser of an overlay that namespace lays over
//                                                                  <folder>, with <mine>/up on top and <mine>/work beside it
//   --exe                                                          says first what the kernel says it runs
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/wait.h>
#include <unistd.h>

static int listen_on(int *port, int cloexec) {
    int s = socket(AF_INET, SOCK_STREAM | (cloexec ? SOCK_CLOEXEC : 0), 0), yes = 1;
    setsockopt(s, SOL_SOCKET, SO_REUSEADDR, &yes, sizeof yes);
    struct sockaddr_in at = { .sin_family = AF_INET, .sin_port = htons(*port), .sin_addr.s_addr = htonl(INADDR_LOOPBACK) };
    socklen_t n = sizeof at;
    if (bind(s, (void *)&at, sizeof at) || listen(s, 8) || getsockname(s, (void *)&at, &n)) { perror("listen"); exit(1); }
    *port = ntohs(at.sin_port);
    return s;
}

static void must(int bad, const char *what) {
    if (bad) { perror(what); exit(1); }
}

static void tell(const char *path, const char *text) {
    int f = open(path, O_WRONLY);
    must(f < 0 || write(f, text, strlen(text)) < 0, path);
    close(f);
}

/// In a child with its own user and mount namespaces: an /opt/intra of its own on a tmpfs, holding `program` bound under
/// the browser's name as a replaced one reads, or an overlay over `lower`; the whole of it cloned detached and handed back.
static int made_tree(const char *program, const char *lower, const char *mine) {
    int both[2];
    must(socketpair(AF_UNIX, SOCK_STREAM, 0, both), "socketpair");
    char byte = 0, control[CMSG_SPACE(sizeof(int))] = "";
    struct iovec one = { .iov_base = &byte, .iov_len = 1 };
    struct msghdr message = { .msg_iov = &one, .msg_iovlen = 1, .msg_control = control, .msg_controllen = sizeof control };
    pid_t child = fork();
    if (!child) {
        char uid[64], gid[64], options[3 * 4096];
        snprintf(uid, sizeof uid, "0 %u 1", geteuid());
        snprintf(gid, sizeof gid, "0 %u 1", getegid());
        must(unshare(CLONE_NEWUSER | CLONE_NEWNS), "unshare");
        tell("/proc/self/setgroups", "deny");
        tell("/proc/self/uid_map", uid);
        tell("/proc/self/gid_map", gid);
        must(mount(0, "/", 0, MS_REC | MS_PRIVATE, 0), "private");
        must(mount("tree", "/mnt", "tmpfs", 0, 0), "tmpfs");
        must(mkdir("/mnt/opt", 0755) || mkdir("/mnt/opt/intra", 0755), "mkdir");
        if (program) {
            const char *at = "/mnt/opt/intra/intra-browser (deleted)";
            int f = open(at, O_CREAT | O_WRONLY, 0755);
            must(f < 0, "create");
            close(f);
            must(mount(program, at, 0, MS_BIND, 0), "bind");
        } else {
            snprintf(options, sizeof options, "lowerdir=%s,upperdir=%s/up,workdir=%s/work,userxattr", lower, mine, mine);
            must(mount("overlay", "/mnt/opt/intra", "overlay", 0, options), "overlay");
        }
        // open_tree, OPEN_TREE_CLONE | AT_RECURSIVE
        int tree = (int)syscall(SYS_open_tree, AT_FDCWD, "/mnt", 1 | AT_RECURSIVE);
        must(tree < 0, "open_tree");
        struct cmsghdr *head = CMSG_FIRSTHDR(&message);
        *head = (struct cmsghdr){ .cmsg_len = CMSG_LEN(sizeof(int)), .cmsg_level = SOL_SOCKET, .cmsg_type = SCM_RIGHTS };
        memcpy(CMSG_DATA(head), &tree, sizeof tree);
        must(sendmsg(both[1], &message, 0) != 1, "send");
        exit(0);
    }
    close(both[1]);
    // Left open across the exec: a detached tree is taken apart when its descriptor closes, and its names with it.
    must(recvmsg(both[0], &message, 0) != 1 || !CMSG_FIRSTHDR(&message), "receive");
    int tree = -1;
    memcpy(&tree, CMSG_DATA(CMSG_FIRSTHDR(&message)), sizeof tree);
    close(both[0]);
    waitpid(child, 0, 0);
    return tree;
}

int main(int argc, char **argv) {
    char self[4096] = "", text[4096] = "", url[256] = "", token[256] = "";
    if (argc < 3 || readlink("/proc/self/exe", self, sizeof self - 1) < 0) return 2;
    if (!strcmp(argv[2], "child") || !strcmp(argv[2], "own-child")) {
        pid_t made = fork();
        if (!made) {
            execl(self, argv[0], argv[1], argv[3], !strcmp(argv[2], "child") ? "--type=renderer" : "--own", (char *)0);
            _exit(127);
        }
        waitpid(made, 0, 0);
        return 0;
    }
    char *what = argv[2], *file = argv[1];
    if (!strcmp(argv[2], "bound") || !strcmp(argv[2], "over")) {
        int bound = !strcmp(argv[2], "bound"), from = bound ? 4 : 5;
        int tree = made_tree(bound ? argv[3] : 0, bound ? 0 : argv[3], bound ? 0 : argv[4]);
        char *next[16] = { argv[0], argv[1] };
        for (int i = from, n = 2; i < argc && n < 15; i++) next[n++] = argv[i];
        syscall(SYS_execveat, tree, bound ? "opt/intra/intra-browser (deleted)" : "opt/intra/intra-browser", next, environ, 0);
        perror("execveat");
        return 1;
    }
    if (!strcmp(argv[2], "titled")) {
        pid_t above = getpid();
        if (fork()) return 0;
        while (getppid() == above) usleep(1000);
        what = strdup(argv[3]);
        file = strdup(argv[1]);
        char *from = argv[0], *to = argv[argc - 1] + strlen(argv[argc - 1]) + 1;
        memset(from, 0, (size_t)(to - from));
        snprintf(from, (size_t)(to - from), "b --type=x");
        argc = 0;
    }
    if (!strcmp(what, "hand")) {
        int port = 0, s = listen_on(&port, 0);
        char fd[32], at[32];
        snprintf(fd, sizeof fd, "--fd=%d", s);
        snprintf(at, sizeof at, "--port=%d", port);
        execl(argv[3], argv[3], argv[1], argv[4], at, fd, (char *)0);
        perror("exec");
        return 1;
    }
    int port = 0, given = -1, stay = 0;
    for (int i = 3; i < argc; i++) {
        if (!strncmp(argv[i], "--port=", 7)) port = atoi(argv[i] + 7);
        if (!strncmp(argv[i], "--fd=", 5)) given = atoi(argv[i] + 5);
        if (!strcmp(argv[i], "--stay")) stay = 1;
        if (!strcmp(argv[i], "--exe")) {
            struct stat it;
            ssize_t n = readlink("/proc/self/exe", text, sizeof text - 1);
            must(n < 0 || stat("/proc/self/exe", &it), "exe");
            text[n] = 0;
            fprintf(stderr, "   it runs %s, device %lu, number %lu, owner %u\n", text, (unsigned long)it.st_dev, (unsigned long)it.st_ino, it.st_uid);
        }
        if (!strncmp(argv[i], "--wait=", 7))
            while (access(argv[i] + 7, F_OK)) usleep(100000);
    }
    FILE *f = fopen(file, "re");
    if (!f || !fread(text, 1, sizeof text - 1, f)) { puts("no hub file"); return 1; }
    fclose(f);
    char *u = strstr(text, "\"url\""), *t = strstr(text, "\"token\"");
    if (!u || !t || sscanf(u + 5, " : \"%255[^\"]", url) != 1 || sscanf(t + 7, " : \"%255[^\"]", token) != 1) return 1;
    int hub = atoi(strrchr(url, ':') + 1);
    if (given < 0) given = listen_on(&port, 1);
    char body[512], request[1024], answer[4096] = "";
    if (!strcmp(what, "attach"))
        snprintf(body, sizeof body, "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"program.attach\",\"params\":{\"name\":\"shell\",\"base\":\"http://127.0.0.1:%d\",\"sets\":[]}}", port);
    else
        snprintf(body, sizeof body, "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"browser-native.tabs\",\"params\":{}}");
    int c = socket(AF_INET, SOCK_STREAM | SOCK_CLOEXEC, 0);
    struct sockaddr_in at = { .sin_family = AF_INET, .sin_port = htons(hub), .sin_addr.s_addr = htonl(INADDR_LOOPBACK) };
    // A press counts only from a process older than its connection by a clock tick (linux.c): the browser is, long since.
    usleep(30000);
    if (connect(c, (void *)&at, sizeof at)) { perror("connect"); return 1; }
    int n = snprintf(request, sizeof request, "POST /rpc HTTP/1.1\r\nHost: 127.0.0.1:%d\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: %zu\r\n\r\n%s", hub, token, strlen(body), body);
    if (write(c, request, n) != n) return 1;
    size_t have = 0;
    for (ssize_t got; have < sizeof answer - 1 && (got = read(c, answer + have, sizeof answer - 1 - have)) > 0;) have += got;
    char *said = strstr(answer, "\r\n\r\n");
    printf("%.300s\n", said ? strchr(said + 4, '{') ? strchr(said + 4, '{') : said + 4 : answer);
    fflush(stdout);
    if (stay) pause();
    return 0;
}
