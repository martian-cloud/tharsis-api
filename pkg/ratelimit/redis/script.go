package redis

// loadBucket reads KEYS[1]'s bucket and refills it to now. ARGV is {capacity, refill rate, tokens to take or refund}.
// A missing bucket is full.
const loadBucket = `
local capacity = tonumber(ARGV[1])
local rate = tonumber(ARGV[2])
local amount = tonumber(ARGV[3])

local state = redis.call('HMGET', KEYS[1], 'tokens', 'updated')
local tokens = tonumber(state[1])
local updated = tonumber(state[2])
local missing = tokens == nil or updated == nil

-- Redis' clock, so replicas with skewed clocks agree on the elapsed time.
local time = redis.call('TIME')
local now = tonumber(time[1]) * 1000000 + tonumber(time[2])

if missing then
  tokens = capacity
  updated = now
end
if now > updated then
  tokens = tokens + (now - updated) / 1000000 * rate
  updated = now
end
-- Capped on every call, so a lowered capacity applies at once.
tokens = math.min(capacity, tokens)
`

// saveBucket writes tokens and updated back. %.17g keeps every digit of the token count, which Lua's default
// number format would drop.
const saveBucket = `
redis.call('HSET', KEYS[1], 'tokens', string.format('%.17g', tokens), 'updated', string.format('%.0f', updated))
-- Once the bucket would be full again it can be dropped: a missing bucket starts full.
redis.call('PEXPIRE', KEYS[1], string.format('%.0f', math.ceil(reset_after / 1000) + 1000))
`

// checkAmount sets allowed if the bucket holds amount tokens, and retry_after (µs) until it would. retry_after
// stays 0 if amount is over the capacity, since waiting won't help.
const checkAmount = `
local allowed = 0
local retry_after = 0
if amount <= tokens then
  allowed = 1
elseif amount <= capacity then
  retry_after = math.ceil((amount - tokens) / rate * 1000000)
end
`

// resetAfter sets reset_after (µs) until the bucket is full.
const resetAfter = `
local reset_after = math.ceil((capacity - tokens) / rate * 1000000)
`

// resultReply returns {allowed, remaining, retry after µs, reset after µs}. Times are whole microseconds because
// Redis truncates Lua numbers to integers in replies.
const resultReply = `
return {allowed, math.floor(tokens), retry_after, reset_after}
`

// takeScript takes amount tokens if the bucket holds them.
//
// A denied take writes nothing: the next take computes the same refill from the older state, and the old TTL is
// still the time to full. That keeps a flood of denied requests from writing to Redis.
const takeScript = loadBucket + checkAmount + `
if allowed == 1 then
  tokens = tokens - amount
end
` + resetAfter + `
if allowed == 1 then
` + saveBucket + `
end
` + resultReply

// peekScript is takeScript without taking or writing anything, so it never creates the bucket.
const peekScript = loadBucket + checkAmount + resetAfter + resultReply

// refundScript adds tokens back to an existing bucket; a missing bucket is already full.
const refundScript = loadBucket + `
if missing then
  return
end

tokens = math.min(capacity, tokens + amount)
` + resetAfter + saveBucket
