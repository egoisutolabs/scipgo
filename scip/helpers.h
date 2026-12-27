#ifndef SCIPGO_HELPERS_H
#define SCIPGO_HELPERS_H

#include <stdint.h>
#include <scip/scip.h>
#include <scip/scipdefplugins.h>
#include <scip/rational.h>
#include <scip/syncstore.h>
#include <tpi/tpi.h>

/* Go-side plugin registry ids travel as uintptr_t; only C ever holds them in
   the void* plugin-data slots, so the Go GC never sees a fake pointer. */
uintptr_t scipgo_branchruleId(SCIP_BRANCHRULE* branchrule);
uintptr_t scipgo_eventhdlrId(SCIP_EVENTHDLR* eventhdlr);
/* Catch tokens travel as uintptr_t in SCIP_EVENTDATA*; only C holds them. */
SCIP_EVENTDATA* scipgo_eventdataFromToken(uintptr_t token);
uintptr_t scipgo_eventdataToken(SCIP_EVENTDATA* data);
uintptr_t scipgo_nodeselId(SCIP_NODESEL* nodesel);
uintptr_t scipgo_pricerId(SCIP_PRICER* pricer);
uintptr_t scipgo_heurId(SCIP_HEUR* heur);
uintptr_t scipgo_sepaId(SCIP_SEPA* sepa);
uintptr_t scipgo_conshdlrId(SCIP_CONSHDLR* conshdlr);
uintptr_t scipgo_propId(SCIP_PROP* prop);
uintptr_t scipgo_presolId(SCIP_PRESOL* presol);

/* hascopy: register a copy callback so the plugin is re-included into sub-SCIPs
   (LNS heuristics, concurrent solve workers). */
SCIP_RETCODE scipgo_includeBranchrule(SCIP* scip, const char* name, const char* desc,
    int priority, int maxdepth, SCIP_Real maxbounddist, int hascopy, uintptr_t data);

SCIP_RETCODE scipgo_includeEventhdlr(SCIP* scip, const char* name, const char* desc,
    int hascopy, uintptr_t data);

SCIP_RETCODE scipgo_includeNodesel(SCIP* scip, const char* name, const char* desc,
    int stdpriority, int memsavepriority, int hascopy, uintptr_t data);

SCIP_RETCODE scipgo_includePricer(SCIP* scip, const char* name, const char* desc,
    int priority, int delay, int hascopy, uintptr_t data);

SCIP_RETCODE scipgo_includeHeur(SCIP* scip, const char* name, const char* desc, char dispchar,
    int priority, int freq, int freqofs, int maxdepth, unsigned int timing, int usessubscip,
    int hascopy, uintptr_t data);

SCIP_RETCODE scipgo_includeSepa(SCIP* scip, const char* name, const char* desc, int priority,
    int freq, SCIP_Real maxbounddist, int usesubscip, int delay, int hascopy, uintptr_t data);

/* haspresol: register PROPPRESOL. hascopy: register PROPCOPY. presolmaxrounds
   is remembered on the Go side; SCIP exposes no getter for it. */
SCIP_RETCODE scipgo_includeProp(SCIP* scip, const char* name, const char* desc,
    int priority, int freq, int delay, unsigned int timing,
    int presolpriority, int presolmaxrounds, unsigned int presoltiming,
    int haspresol, int hascopy, uintptr_t data);

/* hascopy: register PRESOLCOPY. Built on SCIPincludePresolBasic plus the
   copy and free setters. */
SCIP_RETCODE scipgo_includePresol(SCIP* scip, const char* name, const char* desc,
    int priority, int maxrounds, unsigned int timing, int hascopy, uintptr_t data);

SCIP_RETCODE scipgo_includeConshdlr(SCIP* scip, const char* name, const char* desc,
    int enfopriority, int checkpriority, int hascopy, int hasenfops,
    int hassepa, int sepafreq, int sepapriority, int delaysepa,
    int hasprop, int propfreq, int delayprop, unsigned int proptiming, uintptr_t data);

/* Installs a delorig hook on the current original problem so Go learns when
   SCIP frees it (CreateProb, ReadProb, SCIPfree); PROBLEM stage only. */
SCIP_RETCODE scipgo_watchProblem(SCIP* scip);

/* Copies every plugin of source into target (all SCIPcopyPlugins flags on). */
SCIP_RETCODE scipgo_copyPlugins(SCIP* source, SCIP* target, SCIP_Bool* valid);

/* Installs an inert, non-copied event handler whose unique name identifies
   this native instance. It lives until SCIP frees the instance, even if Go's
   plugin-free notifications are missed. */
SCIP_RETCODE scipgo_includeCopyMarker(SCIP* scip, const char* name);

/* Installs a Go-backed message handler (data is the sink's registry id) or
   SCIP's default stdout handler. SCIP only allows this in the Init and
   Problem stages. */
SCIP_RETCODE scipgo_setMessagehdlr(SCIP* scip, uintptr_t data);
SCIP_RETCODE scipgo_setDefaultMessagehdlr(SCIP* scip);

/* Routes process-global SCIP error messages into Go (or restores stderr). */
void scipgo_setErrorPrinting(void);
void scipgo_setErrorPrintingDefault(void);

SCIP_RETCODE scipgo_enableExact(SCIP* scip, SCIP_Bool enable);

/* 1 if the SCIP headers this program was built against define
   SCIP_THREADSAFE, else 0. */
int scipgo_threadSafe(void);

/* Exact (rational) value readout: write a malloc'd string representation of
   the value into *str (free with free()); the caller parses it. */
SCIP_RETCODE scipgo_solValExact(SCIP* scip, SCIP_SOL* sol, SCIP_VAR* var, char** str);
SCIP_RETCODE scipgo_solOrigObjExact(SCIP* scip, SCIP_SOL* sol, char** str);

/* Exact modeling: parse rational strings (NULL bound/side means infinity),
   create the variable or exact-linear constraint, and leave it captured for
   the caller to add. Temporary SCIP_RATIONAL values use buffer memory and
   are freed on every path. On failure after capture the object is released. */
SCIP_RETCODE scipgo_createVarExact(SCIP* scip, SCIP_VAR** var, const char* name,
    const char* lb, const char* ub, const char* obj, SCIP_VARTYPE vartype);
SCIP_RETCODE scipgo_createConsExactLinear(SCIP* scip, SCIP_CONS** cons, const char* name,
    int nvars, SCIP_VAR** vars, const char** coefs, const char* lhs, const char* rhs);

/* Reference count of an LP row. SCIP has no public getter; the binding uses
   this to tell whether dropping the last user capture freed the row. */
int scipgo_rowGetNUses(SCIP_ROW* row);

#endif /* SCIPGO_HELPERS_H */
