# Stage 1: Kernel

The kernel is the small, stable base that every later feature uses. Some of it exists; the rest does not. The [status page](../status.md) has the exact state of each part.

## What you will be able to do

At the end of this stage there is still no feature for an end user to use, but there is a server that runs, keeps each Organization's data walled off, and shows a web page. The pieces, in the order they are being built:

1. **Data.** Keep everything in PostgreSQL, change the database only through checked migrations, and run every query from a SQL file.
2. **Tenancy.** Create an Organization and be sure that nobody else can read or change its data, because the database itself refuses.
3. **Expression.** Write a condition once, in one language, and be told in plain words, when you save it, what is wrong with it.
4. **Jobs.** Ask for work to be done later, on a schedule or again after a failure, and trust that it survives a restart.
5. **Blob storage.** Keep large files outside the database.
6. **The API framework.** Describe an endpoint once and get sign-in, limits and clear errors for free.
7. **Keys and secrets.** Keep secret values in one guarded place, out of logs and records.
8. **Events and audit.** See who did what, because every change is recorded as it happens.
9. **The module interface.** Add a feature as a module without touching the kernel.
10. **The web shell.** Open the product in a browser and find the pages that modules add.

Data is merged. Tenancy, expression and jobs are in review, and the first piece of the web shell is too. The rest is planned.
