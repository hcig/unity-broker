package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"viveSyncBroker/lib"
	messages "viveSyncBroker/pb"
	"viveSyncBroker/persistence"

	"github.com/gorilla/mux"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// readBody reads the request body and writes an error response if that fails.
func readBody(writer http.ResponseWriter, request *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		fmt.Println(err)
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return nil, false
	}
	return body, true
}

// decodeJSONObject decodes body into a JSON object and writes a 400 response if
// the body is not a valid object.
func decodeJSONObject(writer http.ResponseWriter, body []byte) (map[string]any, bool) {
	data := make(map[string]any)
	if err := json.Unmarshal(body, &data); err != nil {
		fmt.Println(err)
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return nil, false
	}
	return data, true
}

// jsonInt extracts an integer from a decoded JSON object. It accepts the
// float64 produced by encoding/json as well as json.Number.
func jsonInt(data map[string]any, key string) (int, bool) {
	switch value := data[key].(type) {
	case float64:
		return int(value), true
	case json.Number:
		i, err := value.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	}
	return 0, false
}

func HomeHandler(writer http.ResponseWriter, request *http.Request) {
	res, err := json.Marshal(map[string]string{
		"/participants": "Get/Set current participant [GET/POST] or set participant data [PATCH]",
		"/trials":       "Get/Set current trial [GET/POST] or set trial data [PATCH]",
	})
	if err != nil {
		return
	}
	_, _ = writer.Write(res)
}

func ParticipantsHandler(writer http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodGet: // Get current number
		part, err := netmgr.Persist.LastParticipant()
		if err != nil && !strings.EqualFold(err.Error(), "no rows in result set") {
			fmt.Println(err)
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = writer.Write([]byte(strconv.Itoa(part)))
	case http.MethodPost: // Set current participant number
		body, ok := readBody(writer, request)
		if !ok {
			return
		}
		bodyMap, ok := decodeJSONObject(writer, body)
		if !ok {
			return
		}
		participant, ok := jsonInt(bodyMap, "participant")
		if !ok {
			http.Error(writer, "missing or invalid 'participant' field", http.StatusBadRequest)
			return
		}
		if err := netmgr.Persist.SetParticipant(participant); err != nil {
			fmt.Println(err)
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		writer.WriteHeader(http.StatusOK)
	case http.MethodPatch: // Add participant data set
		body, ok := readBody(writer, request)
		if !ok {
			return
		}
		data, ok := decodeJSONObject(writer, body)
		if !ok {
			return
		}
		if err := netmgr.Persist.AddParticipantData(data); err != nil {
			fmt.Println(err)
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		writer.WriteHeader(http.StatusCreated)
	default:
		writer.WriteHeader(http.StatusNotImplemented)
		_, _ = writer.Write([]byte("Method not implemented"))
		return
	}
}

func TrialsHandler(writer http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodGet: // Get current number
		// If participant ID was sent; set it
		if request.URL.Query().Has("participant") {
			participant, err := strconv.Atoi(request.URL.Query().Get("participant"))
			if err != nil {
				fmt.Println(err)
				http.Error(writer, err.Error(), http.StatusBadRequest)
				return
			}
			if err = netmgr.Persist.SetParticipant(participant); err != nil {
				fmt.Println(err)
				writer.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		trial, err := netmgr.Persist.LastTrial()
		if err != nil {
			fmt.Println(err)
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = writer.Write([]byte(strconv.Itoa(trial)))
	case http.MethodPost: // Set current trial number
		body, ok := readBody(writer, request)
		if !ok {
			return
		}
		bodyMap, ok := decodeJSONObject(writer, body)
		if !ok {
			return
		}
		trial, ok := jsonInt(bodyMap, "trial")
		if !ok {
			http.Error(writer, "missing or invalid 'trial' field", http.StatusBadRequest)
			return
		}
		if err := netmgr.Persist.SetTrial(trial); err != nil {
			fmt.Println(err)
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		writer.WriteHeader(http.StatusOK)
	case http.MethodPatch: // Add trial data set
		body, ok := readBody(writer, request)
		if !ok {
			return
		}
		data, ok := decodeJSONObject(writer, body)
		if !ok {
			return
		}
		if err := netmgr.Persist.AddTrialData(data); err != nil {
			fmt.Println(err)
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		writer.WriteHeader(http.StatusCreated)
	default:
		writer.WriteHeader(http.StatusNotImplemented)
		_, _ = writer.Write([]byte("Method not implemented"))
		return
	}
}

func QuestionnairesHandler(writer http.ResponseWriter, request *http.Request) {
	body, ok := readBody(writer, request)
	if !ok {
		return
	}
	if err := netmgr.Persist.SaveQuestionnaire(request.URL.Query().Get("kind"), body); err != nil {
		fmt.Println(err)
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	writer.WriteHeader(http.StatusOK)
}

func (nm *NetworkMgr) GesturesOverrideHandler(writer http.ResponseWriter, request *http.Request) {
	body, ok := readBody(writer, request)
	if !ok {
		return
	}
	bodyMap := make(map[string]bool)
	if err := json.Unmarshal(body, &bodyMap); err != nil {
		fmt.Println(err)
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	hasGesture := "0"
	if bodyMap["g"] {
		hasGesture = "1"
	}
	value, err := structpb.NewStruct(map[string]interface{}{
		"g": hasGesture,
		"c": 1,
	})
	if err != nil {
		fmt.Println(err)
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	msg := &messages.Command{
		Timestamp: timestamppb.Now(),
		Command:   messages.CommandType_MsgCommand,
		Payload: &messages.Payload{
			PayloadTypes: &messages.Payload_Msg{
				Msg: &messages.Payload_MsgPayload{
					Receiver: "PoseReceiver",
					Method:   "Override",
					Value:    structpb.NewStructValue(value),
				},
			},
		},
	}
	if err := nm.Persist.AddEntry("manual", msg); err != nil {
		fmt.Println(err)
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	if nm.Pubsub != nil {
		nm.Pubsub.Publish(PubSubTopicBasic, msg)
	}
	writer.WriteHeader(http.StatusOK)
}

/***
 * Endpoints delivering R fragments
 **/

func RConnectionHandler(writer http.ResponseWriter, request *http.Request) {
	if persistence.TSConfig == nil {
		http.Error(writer, "database connection is not configured", http.StatusInternalServerError)
		return
	}
	connVar := lib.CoalesceString(request.URL.Query().Get("name"), persistence.RDefaultConnectionVarName)
	_, _ = writer.Write([]byte(fmt.Sprintf("library(DBI)\n%s <- %s", connVar, persistence.TSConfig.AsRConnection())))
}

func RTimeseriesQueryHandler(writer http.ResponseWriter, request *http.Request) {
	connVar := lib.CoalesceString(request.URL.Query().Get("name"), persistence.RDefaultConnectionVarName)
	queryVar := lib.CoalesceString(request.URL.Query().Get("queryName"), persistence.RDefaultDataQueryVarName)
	vars := mux.Vars(request)
	part, err := strconv.Atoi(vars["part"])
	if err != nil {
		fmt.Println(err)
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	trial, err := strconv.Atoi(vars["trial"])
	if err != nil {
		fmt.Println(err)
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	handler, ok := netmgr.Persist.(*persistence.TimescaleHandler)
	if !ok {
		http.Error(writer, "timescale persistence is not configured", http.StatusInternalServerError)
		return
	}
	_, _ = writer.Write([]byte(fmt.Sprintf(
		`%s <- dbGetQuery(%s, "%s", param = list(%d, %d))`,
		queryVar, connVar, handler.GetTrialQuery(), part, trial,
	)))
}
