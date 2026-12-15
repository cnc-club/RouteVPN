#pragma once
#include <stdint.h>
int RouteValidate(const char *json);
uint64_t RouteStart(const char *json, const char *cache);
void RouteInput(uint64_t id, const void *packet, int size);
int RouteRead(uint64_t id, void *packet, int capacity);
int RouteUpdate(uint64_t id, const char *text);
void RouteStop(uint64_t id);
