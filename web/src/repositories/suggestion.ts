/** Whether a comment suggests lines to put in place of the ones it is about. */
export const suggests = (body: string): boolean => /^```suggestion[ \t]*$/m.test(body);

/** A suggestion block that starts from the line as it is now. */
export const suggestionOf = (line: string): string => `\`\`\`suggestion\n${line}\n\`\`\`\n`;
