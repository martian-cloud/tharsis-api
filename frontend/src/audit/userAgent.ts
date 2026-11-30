// Browsers in the order they're matched: each one's user agent also names the browsers after it, such as Edge's
// naming Chrome and Safari.
const BROWSERS: [RegExp, string][] = [
    [/\bEdg(?:e|A|iOS)?\/(\d+)/, 'Edge'],
    [/\bOPR\/(\d+)/, 'Opera'],
    [/\b(?:Firefox|FxiOS)\/(\d+)/, 'Firefox'],
    [/\b(?:Chrome|CriOS)\/(\d+)/, 'Chrome'],
    [/\bVersion\/(\d+)[^ ]* (?:Mobile\/\S+ )?Safari\//, 'Safari'],
];

// Operating systems in the order they're matched: an iPhone's user agent says "like Mac OS X", and Android's says
// Linux.
const OPERATING_SYSTEMS: [RegExp, string][] = [
    [/\bWindows NT\b/, 'Windows'],
    [/\b(?:iPhone|iPad|iPod)\b/, 'iOS'],
    [/\bAndroid\b/, 'Android'],
    [/\bCrOS\b/, 'ChromeOS'],
    [/\b(?:Mac OS X|Macintosh)\b/, 'macOS'],
    [/\bLinux\b/, 'Linux'],
];

// describeUserAgent names the browser, its major version and the operating system in a browser's user agent, such
// as Chrome 156 on macOS. It returns null for any other client, such as the CLI, whose user agent is short enough
// to show as is.
export function describeUserAgent(userAgent: string): string | null {
    for (const [pattern, browser] of BROWSERS) {
        const match = pattern.exec(userAgent);
        if (match) {
            const os = OPERATING_SYSTEMS.find(([osPattern]) => osPattern.test(userAgent))?.[1];
            return `${browser} ${match[1]}${os ? ` on ${os}` : ''}`;
        }
    }
    return null;
}
