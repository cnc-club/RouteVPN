#pragma once
#include <stdint.h>
int RouteRulesValid(const char *text);
int RouteValidate(const char *json);
uint64_t RouteStart(const char *json, const char *cache);
int RouteCheck(uint64_t id);
void RouteInput(uint64_t id, const void *packet, int size);
int RouteRead(uint64_t id, void *packet, int capacity);
int RouteUpdate(uint64_t id, const char *text);
int RouteRefresh(uint64_t id);
void RouteStop(uint64_t id);
