# clean-inferiors: kill every process and leave only inferior 1 in the list.
# Load with: source clean.gdb
define clean-inferiors
  python
for i in gdb.inferiors():
    if i.pid:
        gdb.execute("kill inferiors %d" % i.num)
gdb.execute("inferior 1")
for i in gdb.inferiors():
    if i.num != 1:
        gdb.execute("remove-inferiors %d" % i.num)
  end
end

# inferior-last: switch to the newest inferior. GDB never reuses a number, so a
# script that may run twice cannot say "inferior 2".
define inferior-last
  python gdb.execute("inferior %d" % gdb.inferiors()[-1].num)
end
