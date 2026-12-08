import { describe, expect, it } from 'vitest';
import { INITIAL_SEARCH_BAR_STATE, SearchBarAction, SearchBarState, searchBarReducer } from './auditEventSearchBarState';

const run = (...actions: SearchBarAction[]): SearchBarState => actions.reduce(searchBarReducer, INITIAL_SEARCH_BAR_STATE);

describe('searchBarReducer', () => {
    it('abandons the field being set on close, but keeps free text and its errors', () => {
        const choosing = run({ type: 'startField', key: 'result', excluded: false, chooseOperator: false }, { type: 'type', text: 'den' }, { type: 'close' });
        expect(choosing).toMatchObject({ open: false, pendingKey: null, text: '' });

        const typed = run({ type: 'type', text: 'nothing' }, { type: 'submitted', errors: ['No action matches "nothing"'] }, { type: 'close' });
        expect(typed).toMatchObject({ open: false, text: 'nothing', errors: ['No action matches "nothing"'] });
    });

    it('keeps the field being set when an open bar is opened again', () => {
        const state = run({ type: 'startField', key: 'actor', excluded: false, chooseOperator: false }, { type: 'open' });
        expect(state.pendingKey).toBe('actor');
    });

    it('drops errors and resets the highlight whenever the text changes', () => {
        const state = run({ type: 'type', text: 'x' }, { type: 'highlight', index: 3 }, { type: 'submitted', errors: ['bad'] }, { type: 'type', text: 'xy' });
        expect(state).toMatchObject({ text: 'xy', highlight: 0, errors: [] });
    });

    it('keeps submitted text only when it had errors', () => {
        expect(run({ type: 'type', text: 'result:maybe' }, { type: 'submitted', errors: ['bad'] }).text).toBe('result:maybe');
        expect(run({ type: 'type', text: 'result:denied' }, { type: 'submitted', errors: [] }).text).toBe('');
    });

    it('opens the operator step on the current operator, and returns to it from the values', () => {
        const choosing = run({ type: 'startField', key: 'action', excluded: true, chooseOperator: true });
        expect(choosing).toMatchObject({ pendingKey: 'action', choosingOperator: true, highlight: 1 });

        const values = searchBarReducer(choosing, { type: 'chooseOperator', excluded: false, text: 'cre' });
        expect(values).toMatchObject({ choosingOperator: false, pendingExcluded: false, text: 'cre', highlight: 0 });

        expect(searchBarReducer(values, { type: 'backToOperator' })).toMatchObject({ choosingOperator: true, text: '', highlight: 0 });
        expect(searchBarReducer(choosing, { type: 'finishField' })).toMatchObject({ pendingKey: null, choosingOperator: false });
    });

    it('leaves the field being set when its chip is cleared, and only then', () => {
        const editing = run({ type: 'startField', key: 'result', excluded: false, chooseOperator: false }, { type: 'type', text: 'f' });
        expect(searchBarReducer(editing, { type: 'fieldCleared', key: 'actor' })).toBe(editing);
        expect(searchBarReducer(editing, { type: 'fieldCleared', key: 'result' })).toMatchObject({ pendingKey: null, text: '' });
    });
});
