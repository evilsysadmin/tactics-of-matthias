import { tacticsSceneFrame } from '../adapters/tacticsSceneFrame.js';
import { tacticsSceneModelFromRemoteWorld } from '../adapters/tacticsWorldScene.js';
import { tacticsReadOnlyTerminal } from '../tacticsSession.js';

const ID = /^[A-Za-z0-9_-]{1,128}$/;
const fail = () => { throw new TypeError('Invalid confirmed Tactics world'); };
const isId = value => typeof value === 'string' && ID.test(value);
const hp = value => Number.isSafeInteger(value) && value >= 0;
const cell = (map, value) => {
  const { x, y } = value || {};
  if (!Number.isSafeInteger(x) || !Number.isSafeInteger(y) ||
    !map.grid[y]?.[x] || ['#', 'X'].includes(map.grid[y][x])) fail();
  return Object.freeze({ x, y });
};
const sameCell = (a, b) => a.x === b.x && a.y === b.y;

export function projectConfirmedTacticsWorld(world, previous = null) {
  if (!world || world.source !== 'remote' || !isId(world.runId)
    || !Number.isSafeInteger(world.worldVersion) || world.worldVersion < 0
    || (previous && (world.runId !== previous.runId
      || world.worldVersion !== previous.worldVersion + 1))) fail();
  if (world.runStatus === 'completed' || world.runStatus === 'defeated') {
    if (world.legalActions != null) fail();
    return tacticsReadOnlyTerminal(world, previous);
  }
  const { state, map, legalActions: legal } = world;
  if (world.runStatus !== 'active' || state?.version !== 1
    || state.mapId !== world.currentMapId || map?.id !== state.mapId
    || !Array.isArray(map.grid) || !['explore', 'combat'].includes(state.phase)
    || state.turnPhase !== 'party' || !Array.isArray(state.party)
    || state.party.length < 1 || state.party.length > 16 || !Array.isArray(state.enemies)
    || state.enemies.length > 256 || !isId(legal?.memberId)
    || !Array.isArray(legal.moves) || !Array.isArray(legal.attacks)
    || typeof legal.wait !== 'boolean') fail();
  const anchor = cell(map, state);
  const combat = state.phase === 'combat';
  const maxes = state.partyMaxHp;
  if (!maxes || typeof maxes !== 'object' || Array.isArray(maxes)
    || Object.keys(maxes).length !== state.party.length) fail();
  const ids = new Set();
  const party = state.party.map(member => {
    const max = maxes[member.id];
    if (!isId(member.id) || ids.has(member.id) || !hp(member.hp)
      || !Object.hasOwn(maxes, member.id) || !hp(max) || max < 1 || member.hp > max) fail();
    ids.add(member.id);
    return Object.freeze({ id: member.id, hp: member.hp, maxHp: max,
      visible: member.hp > 0,
      cell: member.hp > 0 ? (combat ? cell(map, state.partyPositions?.[member.id]) : anchor) : null,
      hpRatio: member.hp / max });
  });
  const actor = party.find(member => member.id === legal.memberId && member.hp > 0);
  if (!actor || legal.wait !== combat) fail();
  if (combat) {
    const current = state.initiative?.order?.[state.initiative.cursor];
    if (current?.kind !== 'party' || current.id !== actor.id) fail();
  } else if (party.find(member => member.hp > 0)?.id !== actor.id) fail();
  const enemyIds = new Set();
  const enemies = state.enemies.map(enemy => {
    if (!isId(enemy.id) || enemyIds.has(enemy.id) || !hp(enemy.hp)) fail();
    enemyIds.add(enemy.id);
    return Object.freeze({ id: enemy.id, hp: enemy.hp, visible: enemy.hp > 0,
      cell: enemy.hp > 0 ? cell(map, enemy.cell) : null, visualType: enemy.id });
  });
  // Project only intents explicitly offered by the authoritative server.
  // Never run gameplay effects, pathfinding or damage calculation here.
  const seenMoves = new Set();
  const moves = legal.moves.map(move => {
    if (move?.kind !== 'move' || move.memberId !== actor.id) fail();
    const to = cell(map, move);
    const key = to.x + ':' + to.y;
    if (seenMoves.has(key)) fail();
    seenMoves.add(key);
    return Object.freeze({ kind: 'move', memberId: actor.id, ...to });
  });
  const seenAttacks = new Set();
  const attacks = legal.attacks.map(attack => {
    if (attack?.kind !== 'attack' || attack.memberId !== actor.id
      || !isId(attack.enemyId) || seenAttacks.has(attack.enemyId)
      || !enemies.some(enemy => enemy.id === attack.enemyId && enemy.visible)) fail();
    seenAttacks.add(attack.enemyId);
    return Object.freeze({ kind: 'attack', memberId: actor.id, enemyId: attack.enemyId });
  });
  const actions = Object.freeze([...moves, ...attacks,
    ...(legal.wait ? [Object.freeze({ kind: 'wait', memberId: actor.id })] : [])]);
  const frame = tacticsSceneFrame(tacticsSceneModelFromRemoteWorld(world, state, {
    selectedMemberId: actor.id, focusCell: actor.cell, party, enemies,
    interaction: { mode: 'hybrid', legalMoves: moves,
      legalTargets: attacks.map(a => ({ ...enemies.find(e => e.id === a.enemyId).cell, enemyId: a.enemyId })) },
  }));
  return Object.freeze({ runId: world.runId, worldVersion: world.worldVersion,
    revision: previous ? previous.revision + 1 : 0, runStatus: 'active',
    party: Object.freeze(party), phase: state.phase, frame, actions });
}

export function selectConfirmedTacticsAction(session, intent) {
  if (!intent || session?.runStatus !== 'active') return null;
  return session.actions.find(action => action.kind === intent.kind
    && (intent.memberId === undefined || intent.memberId === action.memberId)
    && (action.kind === 'wait'
      || (action.kind === 'move' && sameCell(action, intent))
      || (action.kind === 'attack' && action.enemyId === intent.enemyId))) || null;
}
