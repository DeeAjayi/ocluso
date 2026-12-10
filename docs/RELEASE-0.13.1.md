# Ocluso 0.13.1

- **Every line of `ocluso log` ends with its ref**, so `ocluso log --trace` takes it straight from what you see.
- **A block that named no key is no longer reported as "let through later".** A command only you may run, such as
  `ocluso convert`, was linked to the next use of any key. The trace now says it was blocked, why, and how to run it
  yourself, and the app draws no line from it.
- **No "first use in this folder" note for temporary folders**, which agents make all the time. Folders inside your home
  folder still count.
