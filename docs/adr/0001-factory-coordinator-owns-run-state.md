# The Factory coordinator owns run state

Factory runs must survive closing Rex, and a run started outside Rex must have the same approval rules as one started inside it. A coordinator outside Rex owns workflow stages, pending actions, and approvals, and binds each approval to the document revision the user reviewed. This gives Rex and the agent one place to check whether a run can advance.
