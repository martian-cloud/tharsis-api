import { describe, expect, it } from 'vitest';
import { applyTerm, exclusionOperators, IS, IS_NOT, listField, SearchConfig, searchConfigErrors, selectedOperator, singleField } from './searchFields';

interface Filters {
    results: string[]
    actor: string | null
    excluded: string[]
}

const NONE: Filters = { results: [], actor: null, excluded: [] };

const operators = (key: string) => exclusionOperators<Filters>(key, f => f.excluded, (f, excluded) => ({ ...f, excluded }));

const RESULT = listField<Filters, object>({
    key: 'result',
    title: 'Result',
    queryKey: 'result',
    suggestions: { kind: 'list', options: () => [{ value: 'DENIED', label: 'denied' }, { value: 'SUCCESS', label: 'success' }] },
    operators: operators('result'),
    values: f => f.results,
    setValues: (f, results) => ({ ...f, results }),
});

const ACTOR = singleField<Filters, object>({
    key: 'actor',
    title: 'Actor',
    queryKey: 'actor',
    suggestions: { kind: 'freeForm', hint: 'an actor' },
    operators: operators('actor'),
    read: f => f.actor ? { value: f.actor, label: f.actor } : null,
    write: (f, option) => ({ ...f, actor: option?.value ?? null }),
});

const DENIED = { value: 'DENIED', label: 'denied' };
const SUCCESS = { value: 'SUCCESS', label: 'success' };

const applied = (result: ReturnType<typeof applyTerm<Filters, object>>) => {
    if ('error' in result) {
        throw new Error(result.error);
    }
    return result.filters;
};

describe('field builders', () => {
    it('put an emptied field back on its default operator, however its values go', () => {
        const excluding = applied(applyTerm(NONE, RESULT, DENIED, IS_NOT, {}));
        expect(selectedOperator(excluding, RESULT)).toBe(IS_NOT);
        expect(RESULT.remove(excluding, DENIED)).toEqual(NONE);
        expect(RESULT.clear(excluding)).toEqual(NONE);

        const actor = applied(applyTerm(NONE, ACTOR, { value: 'alice', label: 'alice' }, IS_NOT, {}));
        expect(actor.excluded).toEqual(['actor']);
        expect(ACTOR.clear(actor)).toEqual(NONE);
    });

    it('label list values from the options, and others as they are', () => {
        expect(RESULT.selected({ ...NONE, results: ['DENIED', 'MAYBE'] }, {})).toEqual([DENIED, { value: 'MAYBE', label: 'MAYBE' }]);
    });
});

describe('applyTerm', () => {
    it('holds a field one way, which loses nothing', () => {
        const both = applied(applyTerm(applied(applyTerm(NONE, RESULT, DENIED, IS, {})), RESULT, SUCCESS, IS, {}));
        // Excluding a value the field includes removes it.
        expect(applied(applyTerm(both, RESULT, SUCCESS, IS_NOT, {}))).toMatchObject({ results: ['DENIED'], excluded: [] });
        // Including a value while the field excludes others replaces them.
        const excluding = applied(applyTerm(NONE, RESULT, SUCCESS, IS_NOT, {}));
        expect(applied(applyTerm(excluding, RESULT, DENIED, IS, {}))).toEqual({ ...NONE, results: ['DENIED'] });
        expect(applyTerm(excluding, RESULT, SUCCESS, IS, {})).toEqual({ error: 'Result already excludes success' });
    });

    it('refuses an operator the field does not have', () => {
        const plain = { ...ACTOR, operators: undefined };
        expect(applyTerm(NONE, plain, { value: 'alice', label: 'alice' }, IS_NOT, {})).toEqual({ error: "Actor can't be excluded" });
    });
});

describe('searchConfigErrors', () => {
    it('finds fields that share a key or query key, and operators that cannot be typed', () => {
        const config: SearchConfig<Filters, object> = {
            fields: [
                RESULT,
                { ...ACTOR, queryKey: 'result' },
                { ...ACTOR, key: 'result', queryKey: 'who', operators: { ...operators('x'), options: [{ key: 'a', label: 'a' }, { key: 'b', label: 'b' }] } },
            ],
            freeText: { field: 'missing' },
        };
        expect(searchConfigErrors(config)).toEqual([
            'Two fields have the key "result"',
            'Two fields have the query key "result"',
            'The free-text field "missing" isn\'t one of the fields',
            'Actor\'s operator "b" has no symbol to type it with',
        ]);
        expect(searchConfigErrors({ ...config, fields: [RESULT, ACTOR], freeText: undefined })).toEqual([]);
    });
});
