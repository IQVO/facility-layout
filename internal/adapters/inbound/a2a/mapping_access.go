package a2a

import "github.com/claudioed/facility-layout/internal/domain/aisle"

// accessProfileWire is the skill-boundary form of an aisle's access profile (ADR 0054):
// the default class and the level map, each "" / nil -- omitted -- when the
// profile declares none, so an answer for an aisle that never declared one
// is byte-identical to what it was before the profile existed.
func accessProfileWire(profile aisle.AccessProfile) (accessClass string, levelAccess map[string]string) {
	if len(profile.Levels) > 0 {
		levelAccess = make(map[string]string, len(profile.Levels))
		for level, class := range profile.Levels {
			levelAccess[level] = string(class)
		}
	}
	return string(profile.Default), levelAccess
}
