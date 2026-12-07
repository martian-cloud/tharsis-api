import { ThemeProvider } from '@mui/material/styles';
import { render as rtlRender, screen } from '@testing-library/react';
import { ReactElement } from 'react';
import { describe, expect, it } from 'vitest';
import theme from '../theme';
import NamespaceAvatar, { getNamespaceInitials } from './NamespaceAvatar';

const render = (ui: ReactElement) => rtlRender(<ThemeProvider theme={theme}>{ui}</ThemeProvider>);

describe('getNamespaceInitials', () => {
    it.each([
        ['prod-network', 'PN'],
        ['prod_db', 'PD'],
        ['my-cool-app', 'MC'],
        ['-foo', 'F'],
        ['foo--bar', 'FB'],
        ['production', 'P'],
        ['abc', 'A'],
        ['', ''],
    ])('%s => %s', (name, expected) => {
        expect(getNamespaceInitials(name)).toBe(expected);
    });
});

describe('NamespaceAvatar', () => {
    it('shows two letters for a hyphenated name', () => {
        render(<NamespaceAvatar name="prod-network" />);
        expect(screen.getByText('PN')).toBeInTheDocument();
    });
});
